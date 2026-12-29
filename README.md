# TakeSort

Uma maneira facil de organizar suas filmagens. Copie tudo para uma pasta e o TakeSort se encarrega de organizar os arquivos para voce.

Monitora a pasta `/media/temp` e organiza os arquivos em `/media/{YYYY}/{YYYY-MM-DD}/`.
A mesma regra vale para a importação default, custom e automática, dentro de cada grupo:

| Conteúdo do grupo | Vídeos | Fotos JPEG | RAW | Áudios |
|-------------------|--------|------------|-----|--------|
| Fotos e vídeos | `videos/` | `photo/` | `photo/raw/` | `audio/` |
| Vídeos, sem fotos | Raiz | — | — | `audio/` |
| Fotos, sem vídeos | — | Raiz | `raw/` | `audio/` |
| Somente áudio | — | — | — | Raiz |

No modo custom disponivel atravéz interface web, `MM-DD` e `câmera` ficam antes dessa organização quando selecionados.
Proxies (`.lrf`, `.lrv` e `M4ROOT/SUB/*.mp4` da Sony) não são importados: são excluídos da entrada, na hora no modo automático e na limpeza final no modo web, mesmo sem o vídeo original. Os que já foram importados continuam onde estão.
Reconhece vídeos (`.mp4`, `.mov`, `.insv`, `.mts`, `.mxf`, ...), fotos (`.jpg`, `.heic`, `.png`, `.tiff`, ...) e RAW (`.dng`, `.arw`, `.cr3`, `.nef`, ...).
Arquivos `.thm`, `.srt` e qualquer outro formato desconhecido (logs, sidecars do cartão) são excluídos.

Ao importar novos arquivos para uma pasta existente, a aplicação pode reorganizar os arquivos que ele já importou. Por exemplo: se um dia tinha apenas vídeos e você adicionar fotos, os vídeos vão para `videos/` e as fotos para `photo/`. Na web, essas mudanças aparecem na revisão antes de confirmar. Arquivos sem registro no histórico ficam sem alteração

A pasta `/media/temp/app` guarda os dados da aplicação:

- `state/`: histórico de importações, fila da web e registros para retomar movimentações interrompidas.
- `previews/`: miniaturas dos arquivos. São apagadas após a importação concluir com sucesso, desde que nenhum arquivo pendente ou com falha ainda precise delas.

O TakeSort não executa importação e limpezas automáticas dentro de `temp/app`.


O botão **Editar** grava a data alterada no arquivo em segundo plano. A câmera muda apenas a organização das pastas. A importação aguarda as edições; arquivos cuja edição falhou ficam para revisão e os demais seguem. Datas identificadas pelo nome ou pela modificação não são gravadas automaticamente. Arquivos DJI usam a data de modificação como referência inicial. A importação sem alteração de conteúdo prioriza hard link no mesmo filesystem.

A lixeira, ao lado de **Editar**, apaga os arquivos selecionados que ainda estão na entrada, após confirmação. Junto com um vídeo saem o proxy, `.thm` e `.srt` de mesmo nome e o proxy e o XML Sony associados. A exclusão é definitiva, e arquivos já importados nunca são apagados por ela.

## Docker Compose

Uma única imagem pública roda os dois modos. Sem argumentos, inicia a versão web. Use `-mode no-web` para o automático. Ambos leem `/media/temp` e organizam em `/media`.

### Versão web
```yaml
services:
  takesort-web:
    image: pedropinn/takesort:dev-latest
    ports:
      - "8080:8080"
    volumes:
      - /mnt/hdd/media/videos:/media
    environment:
      TZ: America/Sao_Paulo
      TAKESORT_DEBOUNCE_INTERVAL: 2s
      TAKESORT_LOG_LEVEL: info
    restart: unless-stopped
```

### Versão automática

```yaml
services:
  takesort:
    image: pedropinn/takesort:dev-latest
    command: ["-mode", "no-web"]
    volumes:
      - /mnt/hdd/media/videos:/media
    environment:
      TZ: America/Sao_Paulo
      TAKESORT_DEBOUNCE_INTERVAL: 2s
      TAKESORT_LOG_LEVEL: info
    restart: unless-stopped
```

## Configuração

| Variável | Padrão | Descrição |
|----------|--------|-----------|
| `TAKESORT_WATCH_DIR` | `/media/temp` | Pasta monitorada para novos arquivos |
| `TAKESORT_MEDIA_DIR` | `/media` | Pasta raiz para arquivos organizados |
| `TAKESORT_STATE_DIR` | `/media/temp/app/state` | Catálogo de importações, recuperação e fila; por padrão, acompanha `TAKESORT_WATCH_DIR` |
| `TAKESORT_HTTP_ADDR` | `:8080` | Endereço HTTP da interface |
| `TAKESORT_DEBOUNCE_INTERVAL` | `2s` | Intervalo entre verificações de estabilidade dos arquivos |
| `TAKESORT_DEBOUNCE_CHECKS` | `5` | Verificações estáveis seguidas antes de processar um arquivo |
| `TAKESORT_LOG_LEVEL` | `info` | Nível dos logs (`debug`, `info`, `warn`, `error`) |
| `TAKESORT_PREVIEW_CACHE_BYTES` | `536870912` | Limite do cache de pré-visualizações (modo web) |
| `TAKESORT_DONE_RETENTION` | `168h` | Por quanto tempo arquivos importados continuam listados no modo web; `0` mantém para sempre |

Para melhor performance, monte watch e media no mesmo volume/filesystem para que `os.Rename` funcione sem copiar bytes.

A interface é destinada à rede local, sem login. Para acesso externo, proteja-a com VPN ou proxy autenticado.

A imagem unificada inclui ExifTool, FFmpeg e dados de fuso horário nos dois modos.
