# TakeSort

Organize fotos, vídeos, áudios e proxies por data, com revisão pela web ou importação automática em segundo plano.

| Modo | Como funciona | Entrada padrão | Destino padrão |
|---|---|---|---|
| **Web** | Permite revisar datas e câmeras, editar em lote e escolher a organização antes de importar. Arquivos reconhecidos ainda pendentes são importados automaticamente após 30 dias. | `/inbox` | `/media` |
| **Automático** | Monitora a entrada e processa os arquivos assim que ficam estáveis, sem interface de revisão. | `/media/temp` | `/media` |

As instruções abaixo descrevem o código atual do repositório. As imagens com tags `dev-*` e `web-dev-*` acompanham a branch `develop`; as tags estáveis acompanham `main`.

## Início rápido: interface web

### Compilar e rodar com Docker Compose

Requer Docker com o plugin Compose. Na raiz do repositório:

```sh
git clone https://github.com/pedropinn/takesort.git
cd takesort
git switch develop
mkdir -p inbox data state
docker compose -f docker-compose.web.yml up -d --build
```

Abra **http://localhost:8080**. Copie os arquivos para `./inbox`, preferencialmente em uma subpasta por cartão. A descoberta é recursiva e aguarda estabilidade de tamanho e data de modificação.

O [Compose web](docker-compose.web.yml) compila o target `web` do Dockerfile e usa estes diretórios:

| No host | No container | Conteúdo |
|---|---|---|
| `./inbox` | `/inbox` | Arquivos aguardando revisão/importação |
| `./data` | `/media` | Arquivos organizados |
| `./state` | `/state` | Fila persistente, correções, associações, histórico e cache |

Entrada, destino e estado precisam ser diretórios separados, sem sobreposição. Mantenha o estado persistente e com backup. Não execute duas instâncias sobre esses mesmos diretórios, nem o automático sobre a entrada da web.

```sh
# Acompanhar logs
docker compose -f docker-compose.web.yml logs -f takesort-web

# Parar sem remover o container
docker compose -f docker-compose.web.yml stop

# Retomar
docker compose -f docker-compose.web.yml start

# Atualizar o código e reconstruir a imagem local
git pull --ff-only
docker compose -f docker-compose.web.yml up -d --build

# Encerrar e remover os containers; os diretórios montados permanecem
docker compose -f docker-compose.web.yml down
```

Faça atualizações/reinícios quando não houver importação ativa. Os exemplos de atualização por build usam o código do checkout local.

### Usar uma imagem publicada

Para rodar sem clonar ou compilar, salve este exemplo como `compose.web.yaml` em uma pasta própria:

```yaml
services:
  takesort-web:
    image: pedropinn/takesort:web-dev-latest
    ports:
      - "8080:8080"
    volumes:
      - ./inbox:/inbox
      - ./data:/media
      - ./state:/state
    environment:
      TZ: America/Sao_Paulo
      TAKESORT_WATCH_DIR: /inbox
      TAKESORT_MEDIA_DIR: /media
      TAKESORT_STATE_DIR: /state
    restart: unless-stopped
```

```sh
mkdir -p inbox data state
docker compose -f compose.web.yaml pull
docker compose -f compose.web.yaml up -d

# Atualizar para a imagem publicada mais recente
docker compose -f compose.web.yaml pull
docker compose -f compose.web.yaml up -d
```

O exemplo usa a versão de desenvolvimento, com as funcionalidades atuais da `develop`. Para a linha estável, troque a tag por `web-latest` ou por uma versão `web-vX.Y.Z` disponível.

O UID/GID do processo precisa de acesso de leitura e escrita aos três diretórios. Para executar com um usuário específico, adicione, por exemplo, `user: "1000:1000"` ao serviço e ajuste a propriedade dos diretórios para o usuário escolhido.

A interface não tem login. Use na rede local; para acesso externo, proteja com VPN ou um proxy autenticado.

## Usando a web

### Seleção e edição em lote

Os dias começam recolhidos. Selecione arquivos, grupos, dias ou **Selecionar todos**. A seleção é individual por arquivo, mesmo quando RAW/JPG compartilham miniatura ou arquivos associados compartilham câmera.

Em **Editar**, é possível alterar a data, a câmera ou ambas para fotos, vídeos e proxies selecionados. Áudios e outros tipos não são alterados pelo editor.

- A câmera aparece preenchida quando é comum à seleção. Com câmeras diferentes, deixar o campo sem editar preserva os valores individuais.
- Informar uma câmera cria uma atribuição manual; apagar o campo restaura a identificação automática. A atribuição manual tem prioridade.
- Apenas campos editados são aplicados. Alterar somente a câmera preserva as datas.
- Salvar desmarca os arquivos e dias selecionados. Cancelar ou falhar no salvamento mantém a seleção.
- A data corrigida reorganiza os grupos e destinos previstos; sua escrita nos metadados do arquivo ocorre na importação. A edição de câmera altera a associação na fila, sem regravar o modelo da câmera no original.

### Importar default

**Importar default** abre descrições opcionais por dia. **Avançar** mostra a árvore de destinos e **Voltar** permite revisar os textos. Uma descrição como `trilha guararema` produz `2026/2026-11-17 trilha guararema/`; vazia, mantém `2026/2026-11-17/`.

Esse modo usa a estrutura do automático, descrita na tabela de formatos abaixo, mantendo os dias separados. Importa somente os arquivos selecionados. As opções do modal custom não alteram esse rascunho.

### Importar custom

**Importar custom** permite combinar três opções, inicialmente desmarcadas:

- **Juntar dias na mesma pasta:** usa a menor data da seleção e uma descrição opcional para a pasta principal.
- **Subpastas com dias exatos:** dentro da pasta conjunta, cria uma subpasta `MM-DD` por dia.
- **Separar por câmera:** acrescenta a câmera antes das pastas de tipo.

O custom sempre separa os formatos: vídeos em `videos`, JPEGs em `photos`, RAWs em `photos/raw`, áudios em `audio` e proxies em `videos/proxy`. Sem juntar dias, cada dia pode ter sua descrição. Quando a câmera não foi identificada, a separação usa `não identificada`.

Exemplo com todas as opções:

```text
2026/
└── 2026-05-31 viagem/
    └── 05-31/
        └── DJI 360/
            ├── videos/
            │   └── proxy/
            ├── photos/
            │   └── raw/
            └── audio/
```

Datas de anos diferentes que produzam a mesma subpasta `MM-DD` exigem importações separadas. Revise a árvore antes de **Confirmar importação**; alterações nas opções exigem nova revisão. Fechar ou cancelar o modal mantém a seleção. As regras de destino se aplicam a novas importações, sem migrar arquivos já importados ou destinos já confirmados na fila.

### Datas e câmeras

Para fotos, vídeos e proxies reconhecidos, a data segue esta prioridade:

1. Correção manual na web.
2. Metadados válidos de captura.
3. Nome DJI/CAM com data e hora reconhecidas.
4. Data de modificação do arquivo.

O automático usa as mesmas fontes, sem a etapa de correção manual. Áudios mantêm a resolução pelo nome reconhecido e, na ausência dele, pela modificação. A data da seleção é conferida antes da revisão dos destinos.

A correção manual do dia preserva o horário conhecido; quando necessário usa o horário do nome DJI/CAM ou `00:00:00`. Correções manuais sobrevivem a atualizações e reinícios. Offsets explícitos são respeitados; horários sem fuso usam `TZ`, com fallback `America/Sao_Paulo`. Os campos QuickTime de criação são escritos em UTC.

A câmera prioriza atribuição manual, metadados, associação por mesmo nome-base na mesma pasta e regras de nome/extensão. Modelos divergentes nos arquivos associados sinalizam conflito. Um `.ARW` sem modelo identificado pode indicar apenas `Sony`.

Arquivos `.OSV` e nomes `CAM_<14 dígitos>_<sequência>_D` com extensões JPG, LRF, WAV ou OSV podem identificar `DJI 360`. Nesse contexto, o modelo `OQ001` também é exibido como `DJI 360`. O valor bruto continua preservado; um LRF isolado de outra câmera não recebe essa identificação só pela extensão.

### Miniaturas e conferência de metadados

Miniaturas são preparadas no servidor ao descobrir arquivos estáveis, mesmo sem navegador aberto. Ao abrir a página, o navegador carrega as imagens inclusive dos dias recolhidos, com até seis downloads simultâneos e prioridade para dias expandidos. O servidor permite até duas gerações simultâneas. Novas gerações antecipadas pausam durante importações; miniaturas já prontas continuam disponíveis.

RAW e JPG com o mesmo nome-base na mesma pasta compartilham a miniatura do JPG, o cache e um único download, mantendo cartões separados. Extensões são comparadas sem distinguir maiúsculas de minúsculas. Se o JPG estiver ausente, instável ou ilegível, o RAW pode fornecer sua própria miniatura. Todas cabem em 480×320, preservando proporção e orientação. Para vídeos, um proxy de mesmo nome pode fornecer o frame. Não há transcodificação dos originais nem player esférico; alguns formatos podem ficar sem preview.

Câmera e data são conferidas em um worker separado, dos dias mais antigos para os mais recentes, com desempate pelo caminho. Cada dia mostra círculos de progresso e contadores **Metadados X/Total** e **Imagens X/Total**. Cada contador desaparece assim que sua etapa termina; avisos de falha permanecem. Uma miniatura compartilhada pronta conclui os dois cartões RAW/JPG.

A leitura usa uma chamada ao ExifTool por tentativa. Erros técnicos têm uma nova tentativa após dois segundos; depois ficam indisponíveis com diagnóstico. A ausência de uma tag em uma leitura válida não causa nova tentativa. Uma câmera conhecida permanece visível durante a releitura.

O cache em disco fica em `/state/previews`, com limite padrão de 512 MiB. Quando é necessário liberar espaço, versões sem referência atual têm prioridade de remoção, seguidas das menos usadas. URLs versionadas permitem cache privado no navegador. Resultados sem miniatura são memorizados por 15 minutos.

### Atualizar arquivos

| Opção | Efeito |
|---|---|
| **Atualizar novos arquivos** | Descobre arquivos e preserva metadados e miniaturas existentes. |
| **Atualizar só metadados** | Relê câmera e data, preservando miniaturas e correções manuais. |
| **Atualizar tudo** | Descobre arquivos, relê metadados e invalida miniaturas para regeneração. |

A descoberta também ocorre em segundo plano. Atualizar preserva importações em andamento e registros concluídos. **Atualizar tudo** invalida versões; não equivale a apagar todo o estado persistente.

### Progresso, falhas e notificações

Durante uma importação, o painel mostra arquivos concluídos e falhas, a etapa do arquivo atual e uma barra global com **GB concluídos / GB totais**. O volume restante inclui os arquivos com falha. **Detalhes** expande a tabela de totais. Tamanhos comuns usam MB abaixo de 1024 MB e GB a partir desse limite; a barra global usa sempre GB.

O botão **ⓘ** ao lado das falhas abre o nome/caminho, código, descrição e detalhe técnico dos erros. Feche por clique externo, Escape ou **Fechar**. O diagnóstico e o resultado da importação persistem após reinícios.

O sininho reúne os últimos 200 avisos de metadados, com contador de não lidas e **Marcar todas como lidas**. Se a gravação de metadados falhar, mas os bytes originais forem importados, o resultado é um aviso, não uma falha de importação. O automático registra esses avisos no log.

O progresso usa SSE, com mudanças enviadas no máximo uma vez por segundo e heartbeat de 15 segundos. Abas ocultas desconectam. A lista acompanha mudanças persistidas, com intervalo mínimo de dois segundos e atualização adiada durante edição/modal. Cópias e hashes intermediários não duplicam o volume concluído.

Quando não há arquivos pendentes, a área principal mostra **Sem arquivos pendentes.**. Falhas temporárias de carregamento são sinalizadas e repetidas com espera progressiva.

### Importação por prazo

Na web, cada arquivo tem um prazo de **30 dias desde a primeira detecção estável**, persistido em `/state`. Arquivos preexistentes começam a contar no primeiro uso. O prazo não é a idade da foto e não é reiniciado por F5.

Após o vencimento, arquivos reconhecidos e elegíveis usam a estrutura default, sem descrições ou opções custom não confirmadas. A importação aguarda a leitura da data; conflitos e falhas ficam para revisão. Formatos desconhecidos e arquivos/diretórios ocultos são preservados pela web. `.THM` e `.SRT` são excluídos ao serem processados pela importação.

## Formatos e organização das pastas

As extensões são reconhecidas sem distinguir maiúsculas de minúsculas. A raiz abaixo de `/media` é sempre `YYYY/YYYY-MM-DD`, acrescida da descrição quando escolhida na web.

| Extensões | Default / automático | Custom, antes de juntar dias ou separar câmeras |
|---|---|---|
| `.mp4`, `.osv` | Diretamente na pasta do dia | `videos/` |
| `.jpg`, `.jpeg` | `photos/jpeg/` | `photos/` |
| `.dng`, `.arw` | `photos/raw/` | `photos/raw/` |
| `.wav` | `audio/` | `audio/` |
| `.lrf`, `.lrv` | `videos/proxy/` | `videos/proxy/` |
| `.thm`, `.srt` | Excluídos ao processar | Excluídos ao processar |

Proxies mantêm o nome-base e recebem a extensão `.mp4`; não há conversão de vídeo. Ler/gravar um contêiner MOV compatível via ExifTool não significa que a extensão `.mov` seja reconhecida para importação: formatos fora da tabela são desconhecidos.

## Gravação de metadados e segurança da importação web

A edição manual de data é aplicada aos campos de captura compatíveis durante a importação. Quando a data vem do nome, a importação preenche campos de captura ausentes. Datas derivadas apenas da modificação não são gravadas.

JPEG, DNG, ARW e contêineres MP4/MOV compatíveis usam ExifTool. OSV/LRF/LRV dependem do formato real detectado, não apenas da extensão. Não são criados sidecars. A escrita usa uma cópia independente e verificada, mesmo no mesmo filesystem: reserve espaço para essa cópia.

Na web, a publicação de bytes sem edição pode aproveitar hard link ou renomeação sem sobrescrita no mesmo filesystem. Entre volumes, usa cópia temporária. Há verificação SHA-256 e a origem só é removida após a publicação verificada. Os hashes de origem e resultado são distintos quando há edição de metadados.

Se o formato não aceitar a escrita ou o ExifTool falhar, a cópia alterada é descartada e os bytes originais são importados com aviso. Falhas de cópia, publicação ou verificação preservam a origem para revisão. Destinos preexistentes não são sobrescritos.

O estado registra as tentativas e os temporários `.takesort-<id>` para recuperação após reiniciar. A limpeza valida a identidade dos arquivos criados; arquivos preexistentes não são removidos. Se a origem já tiver sido removida e o destino estiver verificado, a recuperação preserva o resultado. Mantenha `/state` com backup; não apague `state.json` para limpar miniaturas.

## Modo automático

O automático não tem página web nem fila de revisão de 30 dias: ele processa arquivos novos e preexistentes após a estabilidade.

**Atenção ao conteúdo da entrada:** nesse modo, arquivos de extensão desconhecida são excluídos e diretórios ocultos são removidos. `.THM` e `.SRT` também são excluídos. Arquivos vazios ou sem extensão são encaminhados para `conflicts/errors`, e colisões de destino para `conflicts`, dentro da entrada. Links simbólicos não são seguidos para importar. Esse tratamento difere da preservação feita pela web.

### Compilar e rodar com o Compose do repositório

```sh
mkdir -p data/temp
docker compose -f docker-compose.yml up -d --build
```

Copie os arquivos para `./data/temp`; o destino é `./data`. O [Compose automático](docker-compose.yml) usa o target final `automatic` do Dockerfile. Não use essa entrada para os mesmos arquivos que estiverem sendo revisados na web.

```sh
docker compose -f docker-compose.yml logs -f takesort
docker compose -f docker-compose.yml stop
docker compose -f docker-compose.yml start

# Atualizar após obter o código desejado
git pull --ff-only
docker compose -f docker-compose.yml up -d --build
```

### Usar uma imagem publicada

Salve como `compose.automatic.yaml` em uma pasta própria:

```yaml
services:
  takesort:
    image: pedropinn/takesort:latest
    volumes:
      - ./data:/media
    environment:
      TZ: America/Sao_Paulo
      TAKESORT_DEBOUNCE_INTERVAL: 2s
      TAKESORT_LOG_LEVEL: info
    restart: unless-stopped
```

```sh
mkdir -p data/temp
docker compose -f compose.automatic.yaml pull
docker compose -f compose.automatic.yaml up -d
```

Para acompanhar `develop`, use `dev-latest`. Para atualizar a imagem publicada, repita `pull` e `up -d` com esse mesmo arquivo Compose.

## Execução local sem Docker

Requer **Go 1.25.6 ou superior**, conforme [go.mod](go.mod), ExifTool no `PATH` para metadados e FFmpeg no `PATH` para gerar miniaturas na web. Instale essas ferramentas pelo gerenciador de pacotes do seu sistema. As duas imagens Docker já incluem ExifTool e dados de fuso horário; a imagem web inclui também FFmpeg.

Na raiz do repositório, compile o binário desejado:

```sh
mkdir -p bin
go build -o bin/takesort-web ./cmd/takesort-web/
go build -o bin/takesort ./cmd/takesort/
```

Web, com diretórios locais separados:

```sh
mkdir -p inbox data state
TZ=America/Sao_Paulo \
TAKESORT_WATCH_DIR=./inbox \
TAKESORT_MEDIA_DIR=./data \
TAKESORT_STATE_DIR=./state \
TAKESORT_HTTP_ADDR=:8080 \
./bin/takesort-web
```

Automático, em diretórios próprios:

```sh
mkdir -p automatic-data/temp
TZ=America/Sao_Paulo \
TAKESORT_WATCH_DIR=./automatic-data/temp \
TAKESORT_MEDIA_DIR=./automatic-data \
./bin/takesort
```

Os comandos acima usam sintaxe de shell POSIX. Encerre com `Ctrl+C` para sinalizar o processo. Sem variáveis explícitas, os binários usam os caminhos absolutos da tabela de configuração.

## Configuração

| Variável | Web | Automático | Uso |
|---|---|---|---|
| `TAKESORT_WATCH_DIR` | `/inbox` | `/media/temp` | Entrada monitorada |
| `TAKESORT_MEDIA_DIR` | `/media` | `/media` | Raiz dos arquivos organizados |
| `TAKESORT_STATE_DIR` | `/state` | Não se aplica | Estado persistente e cache web |
| `TAKESORT_HTTP_ADDR` | `:8080` | Não se aplica | Endereço de escuta HTTP |
| `TAKESORT_DEBOUNCE_INTERVAL` | `2s` | `2s` | Intervalo entre verificações; duração positiva |
| `TAKESORT_DEBOUNCE_CHECKS` | `5` | `5` | Verificações de estabilidade; inteiro ≥ 1 |
| `TAKESORT_PREVIEW_CACHE_BYTES` | `536870912` (512 MiB) | Não se aplica | Limite do cache; inteiro positivo em bytes |
| `TAKESORT_LOG_LEVEL` | Não controla o logger web atual | `info` | Nível do automático: `debug`, `info`, `warn`, `error` |
| `TZ` | Fallback das datas: `America/Sao_Paulo` | Fallback das datas: `America/Sao_Paulo` | Fuso para horários de captura sem offset; os exemplos Compose definem `America/Sao_Paulo` |

O carregador compartilhado também valida `TAKESORT_LOG_LEVEL` na web, embora o processo web não aplique esse nível ao logger. `TZ` não substitui offsets explícitos dos arquivos. O prazo de 30 dias da web é fixo; não existe variável para desativá-lo.

Para reduzir cópias de bytes, mantenha entrada e destino no mesmo filesystem. A escrita de metadados e a importação entre volumes ainda exigem espaço temporário; a verificação de integridade também lê os arquivos.

## Desenvolvimento e validação

```sh
go test ./...
go vet ./...
golangci-lint run ./...
```

O CI usa `golangci-lint v2.11.3`. Instale ExifTool e FFmpeg para exercitar os testes que dependem dessas ferramentas; testes com dependência ausente podem ser pulados.

Comandos disponíveis no [Makefile](Makefile):

| Comando | Efeito |
|---|---|
| `make build` | Compila somente `bin/takesort` (automático) |
| `make run` | Compila e executa o automático, respeitando as variáveis de ambiente |
| `make test` | Executa `go test ./... -v` |
| `make lint` | Executa `golangci-lint run ./...` |
| `make clean` | Remove `bin/` |
| `make docker-build` | Constrói a imagem local `takesort` do automático |
| `make docker-up`, `make docker-down`, `make docker-logs` | Operam o Compose automático |
| `make docker-push DOCKERHUB_USERNAME=usuario` | Constrói e publica a imagem automática `usuario/takesort:latest` |
| `make release VERSION=vX.Y.Z` | Cria e envia uma tag Git; veja a política de publicação abaixo |

Para construir somente a imagem web local:

```sh
docker build --target web -t takesort:web-local .
```

### Imagens e publicação

Os workflows [CI](.github/workflows/ci.yml) e [Release](.github/workflows/release.yml) são a fonte das verificações e da publicação. Em pushes para `main` e `develop`, Release executa testes e publica imagens `linux/amd64` e `linux/arm64` em `pedropinn/takesort`, conforme a conta Docker Hub configurada no workflow.

| Branch | Automático | Web |
|---|---|---|
| `main` | `latest`, `vX.Y.Z`, `vX.Y` | `web-latest`, `web-vX.Y.Z`, `web-vX.Y` |
| `develop` | `dev-latest`, `dev-<sha>` | `web-dev-latest`, `web-dev-<sha>` |

Na `main`, o workflow incrementa o patch e cria a tag Git. O comando `make release` apenas cria/envia uma tag: o workflow atual é disparado por pushes nas branches, não por tags isoladas. As tags de desenvolvimento usam os sete primeiros caracteres do commit; as tags por versão/commit estão sujeitas à limpeza de imagens antigas configurada no workflow.

## Referência da API web

A interface e a API compartilham o mesmo servidor, sem autenticação própria.

| Método e rota | Uso |
|---|---|
| `GET /api/files` | Estado da fila, arquivos, opções e notificações |
| `POST /api/update` | Atualizar data e/ou atribuição de câmera da seleção |
| `POST /api/plan` | Conferir datas e planejar os destinos |
| `POST /api/import` | Confirmar e enfileirar a importação revisada |
| `POST /api/refresh` | Atualizar usando `{"mode":"new"}`, `{"mode":"metadata"}` ou `{"mode":"all"}`; sem modo, usa `all` |
| `GET /api/preview/{id}` | Miniatura; a interface usa `?v=<previewKey>` para cache versionado |
| `GET /api/import-progress` | Snapshot do progresso |
| `GET /api/import-progress/events` | Eventos SSE de progresso |
| `GET /api/import-progress/failures` | Arquivos e diagnósticos das falhas |
| `POST /api/import-progress/dismiss` | Fechar o resultado de uma importação encerrada |
| `GET /api/import-error-codes` | Catálogo de códigos, nomes e descrições dos erros |
| `GET /api/notifications` | Avisos persistidos |
| `POST /api/notifications/read` | Marcar os avisos como lidos |

Erros de importação usam `importerr.ErrorCode`, preservam `errors.Is`/`errors.As` e incluem causas associadas de rollback. O campo textual `error` permanece disponível junto de `errorDetails` e `warningDetails`; erros HTTP incluem `X-Import-Error-Code`. Registros antigos sem diagnóstico estruturado usam `IMPORT_LEGACY_ERROR`. Datas expõem `dateSource` e `captureTime`; o modelo bruto da câmera aparece em `model`.
