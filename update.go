package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Release builds can set these at link time. Only the public signing key
// belongs in the client. The default build has no update channel.
var (
	appVersion        = "0.0.0"
	updateManifestURL string
	updatePublicKey   string
)

const (
	maxUpdateManifest = 16 << 10
	maxUpdateSize     = 32 << 20
	updateStagePrefix = ".estacao-update-"
)

type updateRelease struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

type signedUpdate struct {
	release   updateRelease
	manifest  []byte
	signature []byte
}

func updateVersion(value string) ([3]uint32, error) {
	var version [3]uint32
	fields := strings.Split(value, ".")
	if len(fields) != len(version) {
		return version, errors.New("Versão da atualização inválida.")
	}
	for i, field := range fields {
		n, err := strconv.ParseUint(field, 10, 32)
		if err != nil || strconv.FormatUint(n, 10) != field {
			return version, errors.New("Versão da atualização inválida.")
		}
		version[i] = uint32(n)
	}
	return version, nil
}

func updateHTTPS(u *url.URL) bool {
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func verifyUpdate(manifest, signature []byte, key ed25519.PublicKey, installed string) (updateRelease, bool, error) {
	var release updateRelease
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, manifest, signature) {
		return release, false, errors.New("A assinatura da atualização é inválida.")
	}
	if err := json.Unmarshal(manifest, &release); err != nil {
		return release, false, errors.New("A descrição da atualização é inválida.")
	}
	next, err := updateVersion(release.Version)
	if err != nil {
		return release, false, err
	}
	current, err := updateVersion(installed)
	if err != nil {
		return release, false, err
	}
	if release.OS != "windows" || release.Arch != "amd64" {
		return release, false, errors.New("A atualização não é compatível com este Windows.")
	}
	asset, err := url.Parse(release.URL)
	digest, digestErr := hex.DecodeString(release.SHA256)
	if err != nil || !updateHTTPS(asset) || digestErr != nil || len(digest) != sha256.Size ||
		release.Size <= 0 || release.Size > maxUpdateSize {
		return release, false, errors.New("O pacote indicado pelo canal de atualização é inválido.")
	}
	return release, slices.Compare(next[:], current[:]) > 0, nil
}

func releasePublicKey(encoded string) (ed25519.PublicKey, error) {
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err == nil {
		public, parseErr := x509.ParsePKIXPublicKey(der)
		if key, ok := public.(ed25519.PublicKey); parseErr == nil && ok {
			return key, nil
		}
	}
	return nil, errors.New("A chave pública do canal de atualização é inválida.")
}

var updateHTTPClient = &http.Client{
	Timeout: 2 * time.Minute,
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !updateHTTPS(r.URL) {
			return errors.New("Redirecionamento inseguro no canal de atualização.")
		}
		return nil
	},
}

func getUpdateFile(ctx context.Context, client *http.Client, address string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || !updateHTTPS(req.URL) {
		return nil, errors.New("O endereço do canal de atualização precisa usar HTTPS.")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Não foi possível acessar o canal de atualização. Verifique a conexão e tente novamente.")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("O canal de atualização respondeu com HTTP %d.", res.StatusCode)
	}
	return res.Body, nil
}

func readUpdateFile(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	body, err := getUpdateFile(ctx, client, address)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return readLimitedUpdateFile(body, limit)
}

func readLimitedUpdateFile(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("Não foi possível ler a descrição da atualização.")
	}
	return data, nil
}

func checkUpdate(ctx context.Context, client *http.Client, address string, key ed25519.PublicKey, installed string) (*signedUpdate, error) {
	index, err := url.Parse(address)
	if err != nil || !updateHTTPS(index) || index.RawQuery != "" || index.ForceQuery {
		return nil, errors.New("O endereço do canal de atualização é inválido.")
	}
	manifest, err := readUpdateFile(ctx, client, index.String(), maxUpdateManifest)
	if err != nil {
		return nil, err
	}
	index.Path += ".sig"
	index.RawPath = ""
	signature, err := readUpdateFile(ctx, client, index.String(), ed25519.SignatureSize)
	if err != nil {
		return nil, err
	}
	release, newer, err := verifyUpdate(manifest, signature, key, installed)
	if err != nil || !newer {
		return nil, err
	}
	return &signedUpdate{release, manifest, signature}, nil
}

func copyUpdateFile(dst io.Writer, src io.Reader, release updateRelease) error {
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(src, release.Size+1))
	if err != nil {
		return err
	}
	if size != release.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), release.SHA256) {
		return errors.New("O tamanho ou a integridade do executável não corresponde à atualização.")
	}
	return nil
}

func downloadUpdate(ctx context.Context, client *http.Client, release updateRelease, path string) error {
	body, err := getUpdateFile(ctx, client, release.URL)
	if err != nil {
		return err
	}
	defer body.Close()
	return writeUpdateFile(path, func(f *os.File) error {
		return copyUpdateFile(f, body, release)
	})
}

func writeUpdateFile(path string, write func(*os.File) error) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if err = write(f); err != nil {
		return err
	}
	return f.Sync()
}

func copyUpdateExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeUpdateFile(dst, func(out *os.File) error {
		_, err := io.Copy(out, in)
		return err
	})
}

// Keep the original executable until the replacement reports a healthy start.
// The staging directory is on the same volume as the installed executable.
func replaceUpdateExecutable(target, stage string, start func() error) (originalAvailable bool, err error) {
	backup := filepath.Join(stage, "previous.exe")
	if err := copyUpdateExecutable(target, backup); err != nil {
		return true, err
	}
	if err := os.Rename(filepath.Join(stage, "next.exe"), target); err != nil {
		return true, err
	}
	if err := start(); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return false, fmt.Errorf("A atualização falhou. O executável anterior está em %s. Restauração: %w", backup, restoreErr)
		}
		return true, fmt.Errorf("A nova versão não iniciou. A versão anterior foi restaurada: %w", err)
	}
	return false, nil
}
