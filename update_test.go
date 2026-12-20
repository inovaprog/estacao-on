package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceUpdateExecutable(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		health     error
	}{
		{"successful start", "new version", nil},
		{"startup failure", "old version", errors.New("startup failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, "Estacao.exe")
			stage := t.TempDir()
			for path, value := range map[string]string{target: "old version", filepath.Join(stage, "next.exe"): "new version"} {
				if err := os.WriteFile(path, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			recoverable, err := replaceUpdateExecutable(target, stage, func() error {
				active, err := os.ReadFile(target)
				if err != nil || string(active) != "new version" {
					t.Fatalf("the new process would start with %q, %v", active, err)
				}
				return tc.health
			})
			if !errors.Is(err, tc.health) || recoverable != (tc.health != nil) {
				t.Fatalf("unexpected result: %v, %v", recoverable, err)
			}
			active, err := os.ReadFile(target)
			if err != nil || string(active) != tc.want {
				t.Fatalf("active executable: got %q, %v, want %q", active, err, tc.want)
			}
		})
	}
}

func TestSignedUpdateChannel(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("Estação On fixture")
	server := httptest.NewUnstartedServer(nil)
	mux := http.NewServeMux()
	server.Config.Handler = mux
	server.StartTLS()
	defer server.Close()

	sum := sha256.Sum256(content)
	release := updateRelease{
		Version: "7.10.0", OS: "windows", Arch: "amd64", URL: server.URL + "/app.exe",
		Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]),
	}
	manifest, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(private, manifest)
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(manifest) })
	mux.HandleFunc("/latest.json.sig", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(signature) })
	mux.HandleFunc("/app.exe", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(content) })
	mux.HandleFunc("/short.exe", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(content[:2]) })
	mux.HandleFunc("/altered.exe", func(w http.ResponseWriter, r *http.Request) {
		changed := append([]byte(nil), content...)
		changed[0] ^= 1
		_, _ = w.Write(changed)
	})
	mux.HandleFunc("/downgrade.exe", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/app.exe", http.StatusFound)
	})

	ctx := context.Background()
	client := server.Client()
	client.CheckRedirect = updateHTTPClient.CheckRedirect
	update, err := checkUpdate(ctx, client, server.URL+"/latest.json", public, "7.9.0")
	if err != nil || update == nil || update.release.Version != "7.10.0" {
		t.Fatalf("expected a newer release, got %v, %v", update, err)
	}
	for _, installed := range []string{"7.10.0", "8.0.0"} {
		if existing, err := checkUpdate(ctx, client, server.URL+"/latest.json", public, installed); existing != nil || err != nil {
			t.Fatalf("unexpected update for %s: %v, %v", installed, existing, err)
		}
	}

	output := filepath.Join(t.TempDir(), "next.exe")
	if err := downloadUpdate(ctx, client, release, output); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != string(content) {
		t.Fatalf("incorrect output: %q, %v", got, err)
	}

	for _, name := range []string{"short.exe", "altered.exe", "downgrade.exe"} {
		t.Run(name, func(t *testing.T) {
			badRelease := release
			badRelease.URL = server.URL + "/" + name
			target := filepath.Join(t.TempDir(), "next.exe")
			if err := downloadUpdate(ctx, client, badRelease, target); err == nil {
				t.Fatal("accepted an invalid download")
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("invalid download left behind: %v", err)
			}
		})
	}

	altered := append([]byte(nil), manifest...)
	altered[0] ^= 1
	if _, _, err := verifyUpdate(altered, signature, public, "7.9.0"); err == nil {
		t.Fatal("accepted a manifest altered after signing")
	}
	release.Arch = "arm64"
	unsupported, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifyUpdate(unsupported, ed25519.Sign(private, unsupported), public, "7.9.0"); err == nil {
		t.Fatal("accepted an incompatible release")
	}
}
