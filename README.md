# TakeSort

Uma maneira facil de organizar suas filmagens. Copie tudo para uma pasta e o TakeSort se encarrega de organizar os arquivos para voce.

Monitora a pasta `/media/temp` e move cada arquivo para `/media/{YYYY}/{YYYY-MM-DD}/` conforme o tipo:


| Extensao | Destino |
|----------|---------|
| `.mp4`, `.osv` | `{YYYY-MM-DD}/` |
| `.jpg`, `.jpeg` | `{YYYY-MM-DD}/photos/jpeg/` |
| `.dng`, `.arw` | `{YYYY-MM-DD}/photos/raw/` |
| `.wav` | `{YYYY-MM-DD}/audio/` |
| `.lrf`, `.lrv` | `{YYYY-MM-DD}/videos/proxy/` |
| `.thm`, `.srt` | Deletado |

## Docker Compose

Uma única imagem pública roda os dois modos. Sem argumentos, ela inicia a web;
use `-mode no-web` para o automático. Ambos leem `/media/temp` e organizam em
`/media`. Escolha apenas um dos exemplos para os mesmos arquivos.

### Versão web

Salve como `docker-compose.web.yml`:

```yaml
services:
  takesort-web:
    image: pedropinn/takesort:dev-latest
    command: ["-mode", "web"]
    ports:
      - "8080:8080"
    volumes:
      - ./data:/media
      - ./state:/state
    environment:
      TZ: America/Sao_Paulo
      TAKESORT_DEBOUNCE_INTERVAL: 2s
      TAKESORT_LOG_LEVEL: info
    restart: unless-stopped
```

### Versão automática

Salve como `docker-compose.yml`. A imagem e os volumes são os mesmos; o modo muda
pela flag e não é necessário expor a porta HTTP:

```yaml
services:
  takesort:
    image: pedropinn/takesort:dev-latest
    command: ["-mode", "no-web"]
    volumes:
      - ./data:/media
      - ./state:/state
    environment:
      TZ: America/Sao_Paulo
      TAKESORT_DEBOUNCE_INTERVAL: 2s
      TAKESORT_LOG_LEVEL: info
    restart: unless-stopped
```

Não é necessário clonar o repositório nem compilar. Para iniciar a web:

```sh
mkdir -p data/temp state
docker compose -f docker-compose.web.yml pull
docker compose -f docker-compose.web.yml up -d
```

Abra `http://localhost:8080` e coloque os arquivos em `./data/temp`.
Para iniciar o automático, use os mesmos comandos com `-f docker-compose.yml`.
Nesse modo, os arquivos são processados assim que ficam estáveis, sem revisão;
extensões desconhecidas são excluídas e diretórios ocultos são removidos.
Na web, desconhecidos e ocultos são preservados, e os reconhecidos pendentes
podem ser importados automaticamente após 30 dias.

Para atualizar a imagem, repita `pull` e `up -d`. Consulte logs com
`docker compose -f docker-compose.web.yml logs -f` e pare com
`docker compose -f docker-compose.web.yml stop` (ou use o arquivo automático).
Ajuste as permissões dos diretórios ao UID/GID do container, podendo definir
`user: "3000:3000"` nos dois exemplos quando esse for o usuário desejado.

A tag `dev-latest` acompanha `develop`, onde a imagem unificada é publicada
primeiro. A linha estável `latest` recebe essa mudança após publicação na `main`.
**Ao migrar para a imagem unificada, instalações automáticas precisam informar
`-mode no-web`, pois o novo padrão é web.** As imagens antigas `web-*` não são
mais atualizadas; use a mesma imagem dos exemplos para os dois modos.

Para desenvolver a partir do código, construa uma única imagem com
`docker build -t takesort:local .` e use `takesort:local` no campo `image` do
Compose escolhido. Os binários `takesort` (automático) e `takesort-web` continuam
disponíveis diretamente na imagem; o entrypoint escolhe entre eles e encaminha
os sinais de encerramento ao processo. `docker run --rm takesort:local --help`
mostra as opções de inicialização.

## Configuracao

| Variavel | Default | Descricao |
|----------|---------|-----------|
| `TAKESORT_WATCH_DIR` | `/media/temp` | Pasta monitorada para novos arquivos |
| `TAKESORT_MEDIA_DIR` | `/media` | Pasta raiz para arquivos organizados |
| `TAKESORT_DEBOUNCE_INTERVAL` | `2s` | Tempo entre verificacoes de estabilidade do arquivo |
| `TAKESORT_LOG_LEVEL` | `info` | Nivel de log (debug, info, warn, error) |

Para melhor performance, monte watch e media no mesmo volume/filesystem para que `os.Rename` funcione sem copiar bytes.

## Importação assistida pela web

O modo web recebe arquivos em `/media/temp`, aguarda revisão e move os selecionados
para `/media`, usando a mesma imagem e os mesmos padrões do automático. A entrada
pode ficar dentro da raiz de mídia, mas nenhum destino de importação pode ficar
dentro da entrada. O estado (`/state`) precisa ficar separado de ambos. Caminhos
personalizados definidos pelas variáveis de ambiente continuam aceitos.
As duas variantes agora reconhecem RAW Sony `.ARW` e vídeo DJI 360 `.OSV`.

```sh
docker compose -f docker-compose.web.yml up -d
```

Abra `http://localhost:8080`. Copie os cartões para `./data/temp`, de preferência em
uma pasta por cartão. A descoberta espera a estabilidade do tamanho/data antes
de disponibilizar os arquivos. Selecione arquivos ou grupos, confira câmera/data,
escolha a organização e revise os destinos antes de confirmar.

A descrição é opcional e pertence ao dia: `trilha guararema` cria
`2026/2026-04-04 trilha guararema/`. Vazia, mantém `2026/2026-04-04/`.
As opções de organização acrescentam tipo e/ou câmera abaixo dessa pasta.
Vídeos e fotos associados continuam sendo arquivos selecionáveis individualmente.

A câmera vem primeiro dos metadados (ExifTool), depois de arquivos associados e
por último de regras de extensão. ARW identifica a fabricante Sony, não o modelo.
Arquivos com mesmo nome-base e extensões diferentes na mesma pasta compartilham
identificação quando ela falta; modelos divergentes são sinalizados. Também é
possível atribuir uma câmera manualmente pelo botão **Editar**. Uma atribuição
manual vazia restaura a identificação automática. A correção manual tem prioridade.

Cada arquivo tem 30 dias desde sua primeira detecção estável, persistidos em
`/state`. Arquivos preexistentes começam esse prazo no primeiro uso. Ao vencer,
a importação usa o padrão automático original, ignorando descrições e layouts
não confirmados. `.THM` e `.SRT` são excluídos; formatos desconhecidos e arquivos
ocultos são preservados. Conflitos e falhas permanecem para revisão, sem sobrescrita.

Mantenha `/state` persistente e com backup: contém a fila, associações e registro
de movimentações para recuperação após reinícios. O diretório precisa ser gravável
pelo UID/GID do container, assim como entrada e destino. Não execute duas instâncias
sobre os mesmos diretórios nem os dois modos sobre a mesma entrada.
No mesmo volume, a publicação usa hard link sem copiar o conteúdo. Entre volumes,
a execução copia para temporário. Volumes sem suporte a hard links usam renomeação
sem sobrescrita; se indisponível, criação exclusiva e cópia verificada do destino.
Em ambos os casos verifica SHA-256 e só remove
a origem após publicar o destino sem sobrescrita. Entre volumes é necessário
espaço para a cópia; a verificação faz leitura dos arquivos.

Miniaturas são preparadas em segundo plano ao descobrir arquivos estáveis, mesmo
com os dias recolhidos ou o navegador fechado. Até duas gerações simultâneas atendem também
solicitações visíveis, que têm prioridade na fila. O preparo antecipado pausa
durante importações e ao atingir o orçamento de cache, evitando regeneração contínua.
As miniaturas são mantidas em cache persistente
em /state/previews. O limite padrão é 512 MiB, configurável por
TAKESORT_PREVIEW_CACHE_BYTES. Ao atingir o limite, somente as menos usadas são
removidas, sem esvaziar todo o cache.
Proxies de mesmo nome e JPEGs incorporados em RAW são aproveitados quando disponíveis.
Nem todo formato OSV/RAW pode ter miniatura; isso não impede organizar o original.
Não há transcodificação dos originais nem player esférico.

A interface é destinada à rede local, sem login. Para acesso externo, proteja-a
com VPN ou proxy autenticado. Não publique a porta diretamente na internet.

| Variável web | Padrão | Uso |
|---|---|---|
| `TAKESORT_WATCH_DIR` | `/media/temp` | Entrada compartilhada pelos dois modos |
| `TAKESORT_MEDIA_DIR` | `/media` | Destino organizado |
| `TAKESORT_STATE_DIR` | `/state` | Fila persistente e cache |
| `TAKESORT_HTTP_ADDR` | `:8080` | Endereço HTTP |

As variáveis de debounce existentes também se aplicam à entrada web.
A imagem unificada inclui ExifTool, FFmpeg e dados de fuso horário nos dois modos.
Tags compartilhadas: `latest`, `vX.Y.Z`, `vX.Y` na main; `dev-latest` e
`dev-<sha>` na develop, com suporte a amd64/arm64. O estado é utilizado pela web;
o automático não depende dele. `TAKESORT_DEBOUNCE_CHECKS` vale para ambos (padrão 5);
`TAKESORT_LOG_LEVEL` controla o logger do automático.

Os proxies `.LRF`/`.LRV` mantêm o nome-base e recebem a extensão `.mp4`.
Arquivos `.OSV` e nomes `CAM_<14 dígitos>_<sequência>_D` com extensão JPG, LRF,
WAV ou OSV identificam `DJI 360` quando não há metadados ou atribuição manual.
Os arquivos associados também recebem essa identificação; LRF isolado de outra
câmera não é considerado DJI 360 só pela extensão.
Nesses arquivos CAM/OSV, o código de modelo `OQ001` (sem distinção de
maiúsculas/minúsculas) é exibido como `DJI 360` e usado nas associações e destinos.
O campo `model` da API e os metadados originais preservam o código bruto.
Outros modelos obtidos por metadados e câmeras atribuídas manualmente mantêm
sua prioridade. As identificações pendentes, inclusive associações em cache,
são recalculadas ao iniciar e ao Atualizar; arquivos já importados não são alterados.

Temporários `.takesort-<id>` representam cópias ainda não finalizadas. Falhas e
cancelamentos desfazem os arquivos criados pela tentativa, após validar o original.
A identidade dos arquivos é registrada no estado para recuperação após reiniciar.
Destinos preexistentes nunca são removidos. Se a limpeza falhar ou a identidade
divergir, o erro informa o caminho preservado para revisão. A tentativa fica com
erro, sem repetição automática. Se a origem já tiver sido removida, o destino
verificado é preservado e a importação é concluída. Registros antigos sem esse
jornal exigem verificação antes de limpar resíduos.

O botão **Atualizar arquivos** abre três opções: **Atualizar novos arquivos**
(descoberta, preservando o cache existente), **Atualizar só metadados** (câmera e
data, preservando previews e correções manuais) e **Atualizar tudo** (descoberta,
metadados e invalidação dos previews, preparados novamente em segundo plano). A API aceita
POST /api/refresh com mode new, metadata ou all; sem modo, equivale a all.
Importações em andamento e arquivos concluídos são preservados.

Câmera e data são lidas numa chamada ao ExifTool por tentativa, fora do bloqueio
da fila, num worker independente das miniaturas e da importação. A conferência
segue a data mais antiga primeiro e desempata pelo caminho. Cada cabeçalho de dia
mostra **Conferindo metadados**, um círculo de progresso e o contador de concluídos
sobre o total daquele dia, atualizados pelo SSE existente. Ao abrir a página,
o navegador carrega também todas as miniaturas, com seis requisições simultâneas,
sem depender da expansão dos dias. Cada dia mantém contadores separados de
**Metadados X/Total** e **Imagens X/Total**; cada contador desaparece assim que
sua própria etapa termina, sem esperar a outra. Avisos de falhas permanecem visíveis. Datas corrigidas redistribuem os totais entre os dias.
Erros técnicos são repetidos uma vez após
2 segundos; depois o resultado fica indisponível com diagnóstico tipado. Ausência
de uma tag numa leitura válida não causa repetição. O estado e as tentativas
sobrevivem a F5/reinícios; atualizar metadados reinicia resultados concluídos.
Uma câmera já conhecida é mantida visível durante a releitura.

O navegador baixa previews ao abrir a página, inclusive nos dias recolhidos;
o servidor também prepara o cache sem depender dessa expansão.
URLs versionadas por original, proxy e geração aceitam cache privado do navegador.
O cache em disco serve acessos repetidos sem executar ExifTool/FFmpeg. Resultados
indisponíveis ficam memorizados por 15 minutos; Atualizar tudo permite tentar
novamente. Escritas são temporárias e revalidadas antes de publicação.

## Importar custom

Selecione os arquivos, grupos ou dias pelos checkboxes da página e abra
**Importar custom**, no canto direito da navbar. O modal permite:

- Juntar dias numa pasta com a menor data da seleção e uma descrição opcional.
- Criar subpastas `MM-DD` quando os dias estiverem juntos.
- Separar por câmera, antes das pastas de tipo.

As três opções começam desmarcadas. A importação customizada sempre separa os
formatos em `videos`, `photos`, `audio` e `videos/proxy`; JPEGs ficam diretamente em
`photos` e RAWs (`.ARW` e `.DNG`) em `photos/raw`.
Exemplo com todas as opções: `2026/2026-05-31 xpto/05-31/DJI 360/photos/raw/`.
Essa separação vale para novas importações custom; arquivos já importados e
destinos já confirmados na fila são preservados.
Sem juntar dias, cada dia pode receber sua própria descrição. Datas de anos
diferentes que produziriam a mesma subpasta MM-DD exigem importações separadas.

Confira a árvore de destinos e confirme dentro do modal. Alterar uma opção
exige revisar novamente. Fechar o modal ou pressionar Escape mantém a seleção.
Data e câmera são editadas no botão **Editar**, junto à seleção. O botão
**Atualizar arquivos** fica à direita da navbar, ao lado
de **Importar custom**. Quando a fila está vazia, a área principal mostra apenas
**Sem arquivos pendentes.**; falhas de carregamento ou atualização continuam visíveis.
O modo automático e o vencimento de 30 dias continuam usando as regras originais.

## Importar default

O botão **Importar default**, à esquerda da navbar, usa a seleção da página e
abre somente as descrições opcionais dos dias. Cada campo mostra a prévia da
pasta: `2026-11-17` ou `2026-11-17 trilha guararema`. **Avançar** abre a revisão;
**Voltar** permite corrigir os textos antes de confirmar.

Esse fluxo mantém a estrutura do automático: vídeos diretamente na pasta do
dia, JPEG em `photos/jpeg`, RAW em `photos/raw`, áudios em `audio` e proxies em
`videos/proxy`. Cada dia permanece separado. As opções e descrições do modal custom
não alteram o rascunho default. Selecionar parte de um dia importa somente os
arquivos selecionados. O vencimento automático continua sem descrições.

## Datas de gravação e edição em lote

Selecione fotos, vídeos ou proxies e use **Editar**, junto aos controles de
seleção. Áudios e outros tipos não são alterados pelo editor. O editor preenche
a câmera identificada quando a seleção tem uma câmera comum.
Se houver câmeras diferentes, o campo indica valores diferentes; mantê-lo sem
editar preserva as câmeras de cada arquivo. Editar atribui a câmera informada à
seleção; apagar restaura a identificação automática. Apenas os campos alterados
são enviados, permitindo corrigir somente a câmera sem mudar as datas.
A edição da data muda o dia na fila e nas pastas; os metadados são gravados
somente na importação. O horário
original é preservado, usando o nome DJI/CAM quando necessário e 00:00:00 quando
não houver horário conhecido. Cancelar não modifica a seleção.

Na web (default, custom e após 30 dias) e no daemon, fotos e vídeos usam a
prioridade: correção manual, metadados válidos de captura, nome DJI/CAM e por
último modificação. A leitura de datas termina antes da revisão dos destinos.
Áudios mantêm as regras anteriores. Datas manuais sobrevivem a Atualizar e reiniciar.
O campo `dateSource` também admite `metadata`; `captureTime` guarda data e hora.
Offsets explícitos são preservados; timestamps sem fuso usam TZ, por padrão
America/Sao_Paulo. Os campos QuickTime de criação são escritos em UTC.

Quando a data vem do nome, a importação preenche os metadados de captura ausentes.
Uma correção manual substitui os campos de captura compatíveis. Não são gravadas
as datas derivadas apenas da modificação. JPEG, DNG, ARW e contêineres MP4/MOV
compatíveis usam ExifTool; OSV/LRF/LRV dependem do formato real detectado, não da
extensão. Não há sidecars ou transcodificação.

A escrita usa uma cópia independente e verificada, mesmo no mesmo filesystem;
é necessário espaço para essa cópia. A origem permanece intacta até a verificação
e publicação do resultado sem sobrescrita. O estado distingue os hashes da
origem e do resultado para recuperação. Se o formato não aceitar escrita ou o
ExifTool falhar, a cópia alterada é descartada e os bytes originais são importados
com aviso. Falhas de cópia/publicação/verificação preservam a origem para revisão.
Arquivos já importados e movimentações em andamento não são migrados.

O **sininho** à direita da navbar reúne os últimos 200 avisos de metadados da web,
com contador de não lidas e **Marcar todas como lidas**. O histórico persiste em
/state e a leitura é compartilhada entre navegadores. O daemon separado registra
os avisos no log. A API oferece GET /api/notifications e POST
/api/notifications/read; GET /api/files também inclui o histórico.

## Andamento da importação

O painel mostra arquivos concluídos, falhas e uma barra global com GB concluídos /
total. O volume que falta inclui os arquivos com falha, destacados separadamente.
A tabela fica recolhida em **Detalhes**. O botão **ⓘ** abre os caminhos, códigos,
descrições e detalhes técnicos das falhas. O modal fecha por clique externo,
Escape ou Fechar, sem interromper a importação. Os diagnósticos são persistentes.

O backend define `importerr.ErrorCode` e um catálogo com nome/descrição de cada
código, incluindo variantes de permissão, espaço, ausência, conflito, cancelamento
e timeout por operação. Erros preservam `errors.Is`/`errors.As` e erros associados
de rollback. Registros antigos recebem IMPORT_LEGACY_ERROR sem classificação por
comparação de mensagens. Avisos de metadados não contam como falha se a importação
dos bytes originais foi concluída. O texto `error` continua disponível; diagnósticos
estruturados ficam em `errorDetails` e `warningDetails`.

Endpoints: GET /api/import-error-codes, GET /api/import-progress/failures,
GET /api/import-progress, POST /api/import-progress/dismiss e
GET /api/import-progress/events (SSE). Respostas de erro HTTP expõem também
X-Import-Error-Code, mantendo o texto existente para compatibilidade.

Uma conexão SSE recebe mudanças no máximo uma vez por segundo e heartbeat a cada
15 segundos. O produtor é compartilhado entre clientes e para quando não há
ouvintes. Abas ocultas desconectam. A lista atualiza por mudanças persistidas,
com intervalo mínimo de 2 segundos, adiando reconstruções durante edição/modal.
Bytes usam acumuladores atômicos; hashes e cópias intermediárias não duplicam o
volume concluído. Detalhes das falhas são consultados ao abrir ou quando mudam.

Comparação controlada com 400 registros estáveis, 12 segundos e um cliente:
14 requisições/420.658 bytes com polling contra 2 requisições/208.570 bytes com SSE,
incluindo a carga inicial da lista. O stream enviou um snapshot. A CPU do processo
variou 2 contra 1 ticks, amostra pequena demais para inferir ganho de CPU. Essa
comparação não mede cópia de mídia nem atribui o consumo do importador à interface.

Tamanhos comuns usam MB abaixo de 1024 MB e GB a partir desse limite. A barra
global usa sempre GB, com uma casa decimal. O daemon separado continua sem painel.

A descoberta de arquivos não executa ExifTool enquanto bloqueia a fila. Datas e
câmeras são lidas em segundo plano, fora do mutex, e as datas da seleção são
confirmadas antes da revisão/importação, também fora do bloqueio. A importação por
prazo aguarda essa leitura. Recarregar a página exibe Carregando arquivos até a
primeira resposta; falhas temporárias de leitura são repetidas com intervalo
progressivo de 3 a 30 segundos, sem reintroduzir polling contínuo da lista.

Miniaturas de RAW/JPG com o mesmo nome-base na mesma pasta compartilham a fonte JPG,
o cache e um único download no navegador, mantendo cartões e metadados individuais.
Extensões são comparadas sem distinguir maiúsculas de minúsculas. Um JPG ausente,
instável ou ilegível permite recorrer ao RAW. Todas as miniaturas cabem em 480×320,
preservando proporção e orientação. Dias expandidos têm prioridade nos downloads;
os dias recolhidos continuam carregando. Ao liberar espaço no cache, versões sem
referência atual são removidas antes das miniaturas em uso.
