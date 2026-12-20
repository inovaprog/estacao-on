# Estação On — Transmissor e gravador de áudio

Aplicativo portátil para Windows x64 que transmite para Icecast e mantém
um acervo local para resgatar trechos da programação.

## Configurar uma máquina nova

1. Na [última release](https://github.com/inovaprog/estacao-on/releases/latest),
   baixe o ZIP `Estacao-vX.Y.Z-windows.zip`. Extraia para uma pasta permanente
   com permissão de escrita, como `C:\Radio\Estacao On`.
2. Baixe o [FFmpeg para Windows](https://ffmpeg.org/download.html#build-windows)
   e extraia os executáveis. O Estação pode localizar `ffmpeg.exe` na
   pasta do programa, no PATH ou em `C:\ffmpeg`. Também é possível informar
   o caminho completo na aba **Transmissão**.
3. Conecte a entrada de áudio. Abra `Estacao.exe` ou `Configurar.cmd`.
   Em **Geral**, informe o nome da rádio. Clique em **Listar entradas**
   e selecione a fonte DirectShow encontrada.
4. Em **Transmissão**, informe a URL Icecast fornecida pela emissora.
   Use o formato `icecast://usuario:senha@servidor:porta/montagem`.
   O campo fica mascarado e os dados são guardados no `station.json`
   dessa máquina. Para migrar de um BAT antigo, use **Importar BAT**.
5. Em **Gravações**, confira a pasta de destino. Reserve cerca de 42 GB
   para 30 dias de gravação contínua. Salve e abra `Estacao.exe`.
6. Confira se os medidores respondem e se **Gravando** aparece. Clique
   em **Iniciar transmissão** e confira **No ar**. Depois de gravar alguns
   minutos, teste **Resgatar gravação**.
7. Se quiser automatizar a operação, ative **Transmitir ao abrir** e
   **Iniciar com o Windows** em **Geral**. A inicialização acontece no
   login do usuário do Windows.

## Atualizar uma instalação existente

Abra **Verificar atualizações** para baixar e instalar uma versão estável.
A confirmação avisa antes de reiniciar a gravação e a transmissão.
Para atualizar manualmente, feche o aplicativo e substitua apenas
`Estacao.exe` pelo executável do ZIP `-atualizacao.zip`. A instalação
continua usando o `station.json` e o diretório de gravações atuais.

Para migrar da V5/V6, prepare a configuração ao lado do novo executável
com a versão antiga em operação. O
`Configurar.cmd` abre só as configurações. Depois de salvar, feche o
transmissor antigo antes de abrir o Estação On para transmitir.
Preserve o acervo e confira um resgate que inclua trechos antigos e novos.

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

Instalações novas usam por padrão `%LOCALAPPDATA%\Estacao On\Gravacoes`.
As instalações existentes preservam o caminho configurado. Para trocar
a pasta de destino, abra **Configurações → Gravações → Escolher pasta**.
Salve e reabra o app. Os novos segmentos vão para a pasta escolhida.
O resgate continua consultando as pastas anteriores disponíveis. A retenção
automática se aplica à pasta ativa. Planeje a limpeza das pastas antigas
conforme a política da emissora.

A gravação contínua é dividida em segmentos MP3 de cerca de um minuto, com retenção
de 30 dias na pasta ativa.

Clique em **Resgatar gravação** e escolha a data de início. Arraste na linha
do tempo para marcar o trecho. O verde indica áudio disponível e o cinza
indica lacunas. Use os campos de data e hora para ajustar com precisão. Os
atalhos **15 minutos**, **1 hora** e **2 horas** preenchem o fim a partir
desse início. Você também pode escolher o fim manualmente. Ao salvar, escolha o nome
e a pasta na janela **Salvar gravação em MP3**. É possível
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

Guarde o `station.json` junto ao executável. Ele contém o endereço e a
credencial de transmissão de cada instalação. Faça cópias em local seguro.
O ZIP de instalação pública contém o executável, `Configurar.cmd` e este guia.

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

Use `./build-windows.sh` para gerar o ZIP de instalação genérico e o
ZIP com apenas o executável para atualização. A opção `--private`
gera um pacote local com as configurações de um BAT existente. O pacote
privado, o BAT e o `station.json` ficam fora do Git e das releases.

## Distribuição pelo GitHub Releases

O botão **Verificar atualizações** consulta o manifesto da release estável
mais recente de [Estação On](https://github.com/inovaprog/estacao-on/releases/latest).
O executável é baixado do endereço da versão indicada no manifesto e
validado usando a chave pública incluída no app. A consulta é pública e
dispensa conta ou token do GitHub na rádio.

A primeira instalação com esse recurso é feita substituindo apenas o
executável. O mesmo pacote serve para várias emissoras. Cada instalação
mantém seu próprio `station.json` e acervo fora do GitHub.

O workflow **CI** roda os testes em Linux e Windows nos PRs para a
`main`. A proteção da branch exige esses checks antes do merge. Quando
um merge muda o arquivo `VERSION`, o workflow **Release** cria a tag,
prepara o executável e o manifesto assinado e publica a versão. O ZIP serve para
instalação manual. O atualizador usa o executável, o manifesto e a assinatura.

A chave privada fica no segredo `ESTACAO_RELEASE_SIGNING_KEY` do ambiente
`release`, restrito à `main`. Guarde uma cópia segura da chave fora do
repositório e use a mesma chave para as versões seguintes. Para preparar
os anexos localmente, execute `./scripts/prepare-release.sh` com a versão
e o caminho da chave. Releases de teste e rascunhos ficam fora do canal estável.

Para validar em uma instalação de teste no Windows, use dois builds com o
mesmo canal e a mesma chave pública. Para usar um endereço de teste, passe
`ESTACAO_UPDATE_URL` e `ESTACAO_UPDATE_PUBLIC_KEY` a `./build-windows.sh --update-only`.
Instale o anterior, publique o mais
recente no canal de teste e confirme que o botão oferece a atualização.
Confira a retomada da gravação, da transmissão automática e do resgate de
gravações anteriores. Repita com assinatura inválida, download interrompido
e um executável de teste que encerre antes de sinalizar a inicialização.
Nos dois primeiros casos, a rádio deve seguir aberta. No último, a versão
anterior deve reabrir automaticamente.
