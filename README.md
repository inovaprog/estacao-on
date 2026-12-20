# Estação — Transmissor e gravador de áudio (V7.2)

Versão portátil para Windows 64 bits. Aplicativo de desktop, sem navegador.
O pacote está configurado para Rádio Liderança e utiliza o mesmo FFmpeg e
os mesmos parâmetros da versão anterior.

## Atualizar a V7 ou V7.1 para V7.2

Na instalação já configurada, feche o Estação, extraia o ZIP de atualização
e substitua apenas Estacao.exe na mesma pasta. Não substitua station.json.
Reabra o aplicativo. A V7.2 acelera o resgate reutilizando o áudio MP3
gravado. Ela usa as gravações e configurações da instalação existente.

## Atualizar sem interromper a versão atual durante a preparação

1. Extraia TODOS os arquivos deste ZIP em uma NOVA pasta permanente e com
   permissão de escrita (por exemplo, C:\Radio\Estacao-v7). Não sobrescreva
   a pasta da V5/V6. Faça isso no mesmo usuário Windows da versão anterior.
2. Com a versão antiga ainda funcionando, execute Configurar.cmd.
   Esse modo abre somente as configurações. Não captura, não transmite,
   não grava e não altera a inicialização automática do Windows.
3. Confira o nome da rádio, a fonte, o ganho e a inicialização automática.
   A primeira abertura migra as preferências da V5/V6 salvas em
   %APPDATA%\Rádio Liderança\settings.json. O destino Icecast, a fonte de
   fallback e o caminho FFmpeg foram copiados do radio_init.bat do projeto.
   Se o BAT da máquina do cliente tiver alterações locais, você pode
   importá-lo na aba Transmissão e conferir a fonte resultante.
   O destino fica mascarado na interface. Não altere os valores que
   já funcionam. Salve e feche a configuração.
4. Quando estiver pronto, feche COMPLETAMENTE o aplicativo antigo.
   Abra Estacao.exe. Por padrão ele inicia a gravação e solicita a
   transmissão automaticamente. Confira "No ar", "Gravando" e os
   medidores de áudio. Não tente rodar dois transmissores em paralelo.
5. Teste um resgate abrangendo instantes antes e depois da atualização.
   Confira o MP3 gerado na Área de Trabalho.

Se a opção "Iniciar com o Windows" estiver marcada, ao abrir a V7 ela
passa a usar o mesmo registro de inicialização da versão anterior.
Esse mecanismo funciona quando o usuário entra no Windows (não como
serviço antes do login). A opção "Transmitir ao abrir" controla o
início automático da transmissão.

## Uso diário

- O botão de transmissão permite parar ou voltar ao ar.
- A gravação local continua mesmo com a transmissão parada ou com
  o Icecast indisponível, desde que o aplicativo e a captura estejam ativos.
- Ajuste o volume pelo controle deslizante ou pelos botões + e -.
  O ganho é salvo em station.json. Restaurar volta para 0 dB.
- Os medidores L/R mostram a entrada antes do ganho; a barra de saída
  mostra o áudio após o ganho. Se houver clipping, diminua o volume.
- Configurações técnicas ficam separadas do painel principal. Mudanças
  técnicas de configuração entram em vigor na próxima abertura.
- É possível escolher tema claro ou escuro.
- Fechar o aplicativo interrompe a gravação e a transmissão.

## Gravações e resgate

A pasta padrão é a MESMA das V5/V6:

    %LOCALAPPDATA%\Radio Lideranca\Gravacoes

Não mova nem apague essa pasta ao atualizar. O aplicativo usa os mesmos
segmentos MP3 anteriores, com aproximadamente um minuto por segmento e
retenção de 30 dias. O uso contínuo a
128 kbps ocupa aproximadamente 41,5 GB por 30 dias.

Clique em Resgatar gravação, selecione começo e fim por data, hora
e minuto e gere o MP3 diretamente na Área de Trabalho. É possível
recuperar períodos que cruzam reinicializações, falta de energia
ou outras interrupções. O app salta trechos que não foram gravados,
concatena o áudio disponível e informa quanto foi recuperado do
período solicitado. O nome do MP3 terá "_parcial" se houver lacunas.
Se não houver nenhum áudio no intervalo, o aplicativo informa isso.
Não é possível reconstruir áudio que nunca foi gravado; originais são
mantidos e nenhum silêncio artificial é acrescentado às lacunas.

## Configuração externa e outras rádios

O arquivo station.json deve ficar na mesma pasta de Estacao.exe.
O nome da rádio, entrada, ganho, destino, FFmpeg, inicialização,
tema e pasta de gravações são configuráveis. A retenção e os parâmetros
MP3 128 kbps, 44,1 kHz, estéreo permanecem fixos nesta versão para
preservar a compatibilidade com o acervo existente.

ATENÇÃO: o station.json deste pacote contém o endereço de transmissão
real da Rádio Liderança, incluindo a credencial Icecast. É um arquivo
privado. Não compartilhe o ZIP/configuração com terceiros. Antes de
usar em outra rádio, substitua esses dados e use uma pasta de gravações
própria. Mantenha uma cópia segura da configuração.

Não inclua o arquivo radio_init.bat de outra rádio dentro desta pasta
sem conferir suas configurações. Não execute o BAT em paralelo.

## Se precisar voltar à versão anterior

Feche Estação completamente e abra a versão antiga na pasta ORIGINAL.
As preferências antigas e gravações permanecem intactas. Para voltar
a iniciar a versão antiga no login do Windows, desmarque e remarque
a opção de inicialização automática no aplicativo antigo, conferindo
que ele volta ao ar. Não execute as duas versões simultaneamente.

## Compilação para desenvolvimento

Para compilar o executável x64 a partir do repositório:

```sh
mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags='-s -w -H=windowsgui' -o dist/Estacao.exe .
```

Para abrir somente a configuração no Windows, execute `Estacao.exe --setup`.

O script `./build-windows.sh` prepara o pacote privado da Rádio Liderança e
o ZIP de atualização com apenas o executável. Ele requer uma cópia local
de `radio_init.bat`. Mantenha o BAT, as configurações reais e os ZIPs
gerados fora do Git.

O FFmpeg é um pré-requisito externo; a versão procura o caminho
configurado, o PATH e a instalação sob C:\ffmpeg.

## Distribuição de atualizações pelo aplicativo

O botão **Verificar atualizações** usa o canal HTTPS configurado no build.
A primeira instalação com esse recurso pode ser feita substituindo apenas
o executável. O mesmo canal pode atender várias emissoras, com as
configurações de cada uma mantidas na instalação local.

Gere a chave de assinatura Ed25519 fora do repositório e guarde a chave
privada no ambiente de publicação. Passe somente a chave pública ao build.

```sh
umask 077
openssl genpkey -algorithm ED25519 -out /caminho/seguro/estacao-release.pem
ESTACAO_UPDATE_PUBLIC_KEY=$(openssl pkey -in /caminho/seguro/estacao-release.pem \
  -pubout -outform DER | openssl base64 -A) \
ESTACAO_UPDATE_URL=https://updates.example.org/estacao/latest.json \
ESTACAO_VERSION=7.3.0 \
  ./build-windows.sh --update-only
```

Publique o `Estacao.exe` em um endereço HTTPS próprio da versão. O canal deve
servir `latest.json` e `latest.json.sig`. Use os nomes de campos deste exemplo
e substitua o tamanho e o SHA-256 pelos valores do executável publicado.

```json
{
  "version": "7.3.0",
  "os": "windows",
  "arch": "amd64",
  "url": "https://updates.example.org/estacao/7.3.0/Estacao.exe",
  "size": 0,
  "sha256": ""
}
```

Assine o arquivo exato servido pelo canal e publique o executável antes de
anunciar a versão. Sirva o par de metadados com revalidação de cache para
evitar que o cliente receba a assinatura antiga com o manifesto novo.

```sh
wc -c < dist/Estacao-v7.3.0/Estacao.exe
sha256sum dist/Estacao-v7.3.0/Estacao.exe
openssl pkeyutl -sign -rawin -inkey /caminho/seguro/estacao-release.pem \
  -in latest.json -out latest.json.sig
```

Para validar em uma instalação de teste no Windows, use dois builds com o
mesmo canal e a mesma chave pública. Instale o anterior, publique o mais
recente no canal de teste e confirme que o botão oferece a atualização.
Confira a retomada da gravação, da transmissão automática e do resgate de
gravações anteriores. Repita com assinatura inválida, download interrompido
e um executável de teste que encerre antes de sinalizar a inicialização.
Nos dois primeiros casos, a rádio deve seguir aberta. No último, a versão
anterior deve reabrir automaticamente.
