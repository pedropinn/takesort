// Package importerr defines stable, backend-owned import diagnostics.
package importerr

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sort"
	"syscall"
)

type ErrorCode string

const (
	DateEditFailed            ErrorCode = "METADATA_DATE_EDIT_FAILED"
	DateEditChanged           ErrorCode = "METADATA_DATE_EDIT_SOURCE_CHANGED"
	DateEditRecovery          ErrorCode = "METADATA_DATE_EDIT_RECOVERY"
	ImportReview              ErrorCode = "IMPORT_REVIEW_REQUIRED"
	LayoutUnregistered        ErrorCode = "IMPORT_LAYOUT_UNREGISTERED"
	LayoutCatalog             ErrorCode = "IMPORT_LAYOUT_CATALOG"
	LayoutChanged             ErrorCode = "IMPORT_LAYOUT_CHANGED"
	LayoutCollision           ErrorCode = "IMPORT_LAYOUT_COLLISION"
	LayoutMove                ErrorCode = "IMPORT_LAYOUT_MOVE"
	LayoutBusy                ErrorCode = "IMPORT_LAYOUT_BUSY"
	ContentRead               ErrorCode = "IMPORT_CONTENT_READ"
	ContentReadNotFound       ErrorCode = "IMPORT_CONTENT_READ_NOT_FOUND"
	ContentReadPermission     ErrorCode = "IMPORT_CONTENT_READ_PERMISSION_DENIED"
	ContentReadNoSpace        ErrorCode = "IMPORT_CONTENT_READ_NO_SPACE"
	ContentReadExists         ErrorCode = "IMPORT_CONTENT_READ_ALREADY_EXISTS"
	ContentReadCancelled      ErrorCode = "IMPORT_CONTENT_READ_CANCELLED"
	ContentReadTimeout        ErrorCode = "IMPORT_CONTENT_READ_TIMEOUT"
	UnexpectedError           ErrorCode = "IMPORT_UNEXPECTED_ERROR"
	LegacyError               ErrorCode = "IMPORT_LEGACY_ERROR"
	InvalidPath               ErrorCode = "IMPORT_INVALID_PATH"
	InvalidOptions            ErrorCode = "IMPORT_INVALID_OPTIONS"
	InvalidDate               ErrorCode = "IMPORT_INVALID_DATE"
	FileUnavailable           ErrorCode = "IMPORT_FILE_UNAVAILABLE"
	CameraConflict            ErrorCode = "IMPORT_CAMERA_CONFLICT"
	UnsupportedFormat         ErrorCode = "IMPORT_UNSUPPORTED_FORMAT"
	DestinationCollision      ErrorCode = "IMPORT_DESTINATION_COLLISION"
	SourceMissing             ErrorCode = "IMPORT_SOURCE_MISSING"
	SourceChanged             ErrorCode = "IMPORT_SOURCE_CHANGED"
	Interrupted               ErrorCode = "IMPORT_INTERRUPTED"
	DestinationExists         ErrorCode = "IMPORT_DESTINATION_EXISTS"
	RecoveryMismatch          ErrorCode = "IMPORT_RECOVERY_MISMATCH"
	ContentMismatch           ErrorCode = "IMPORT_CONTENT_MISMATCH"
	CopyMismatch              ErrorCode = "IMPORT_COPY_MISMATCH"
	TemporaryInvalid          ErrorCode = "IMPORT_TEMPORARY_INVALID"
	TemporaryMismatch         ErrorCode = "IMPORT_TEMPORARY_MISMATCH"
	RollbackSourceInvalid     ErrorCode = "IMPORT_ROLLBACK_SOURCE_INVALID"
	RollbackUnowned           ErrorCode = "IMPORT_ROLLBACK_UNOWNED"
	RollbackIdentity          ErrorCode = "IMPORT_ROLLBACK_IDENTITY"
	MetadataUnsupported       ErrorCode = "IMPORT_METADATA_UNSUPPORTED"
	MetadataInvalid           ErrorCode = "IMPORT_METADATA_INVALID"
	MetadataMismatch          ErrorCode = "IMPORT_METADATA_MISMATCH"
	SourceOpen                ErrorCode = "IMPORT_SOURCE_OPEN"
	SourceOpenNotFound        ErrorCode = "IMPORT_SOURCE_OPEN_NOT_FOUND"
	SourceOpenPermission      ErrorCode = "IMPORT_SOURCE_OPEN_PERMISSION_DENIED"
	SourceOpenNoSpace         ErrorCode = "IMPORT_SOURCE_OPEN_NO_SPACE"
	SourceOpenExists          ErrorCode = "IMPORT_SOURCE_OPEN_ALREADY_EXISTS"
	SourceOpenCancelled       ErrorCode = "IMPORT_SOURCE_OPEN_CANCELLED"
	SourceOpenTimeout         ErrorCode = "IMPORT_SOURCE_OPEN_TIMEOUT"
	SourceStat                ErrorCode = "IMPORT_SOURCE_STAT"
	SourceStatNotFound        ErrorCode = "IMPORT_SOURCE_STAT_NOT_FOUND"
	SourceStatPermission      ErrorCode = "IMPORT_SOURCE_STAT_PERMISSION_DENIED"
	SourceStatNoSpace         ErrorCode = "IMPORT_SOURCE_STAT_NO_SPACE"
	SourceStatExists          ErrorCode = "IMPORT_SOURCE_STAT_ALREADY_EXISTS"
	SourceStatCancelled       ErrorCode = "IMPORT_SOURCE_STAT_CANCELLED"
	SourceStatTimeout         ErrorCode = "IMPORT_SOURCE_STAT_TIMEOUT"
	HashRead                  ErrorCode = "IMPORT_HASH_READ"
	HashReadNotFound          ErrorCode = "IMPORT_HASH_READ_NOT_FOUND"
	HashReadPermission        ErrorCode = "IMPORT_HASH_READ_PERMISSION_DENIED"
	HashReadNoSpace           ErrorCode = "IMPORT_HASH_READ_NO_SPACE"
	HashReadExists            ErrorCode = "IMPORT_HASH_READ_ALREADY_EXISTS"
	HashReadCancelled         ErrorCode = "IMPORT_HASH_READ_CANCELLED"
	HashReadTimeout           ErrorCode = "IMPORT_HASH_READ_TIMEOUT"
	DestinationOpen           ErrorCode = "IMPORT_DESTINATION_OPEN"
	DestinationOpenNotFound   ErrorCode = "IMPORT_DESTINATION_OPEN_NOT_FOUND"
	DestinationOpenPermission ErrorCode = "IMPORT_DESTINATION_OPEN_PERMISSION_DENIED"
	DestinationOpenNoSpace    ErrorCode = "IMPORT_DESTINATION_OPEN_NO_SPACE"
	DestinationOpenExists     ErrorCode = "IMPORT_DESTINATION_OPEN_ALREADY_EXISTS"
	DestinationOpenCancelled  ErrorCode = "IMPORT_DESTINATION_OPEN_CANCELLED"
	DestinationOpenTimeout    ErrorCode = "IMPORT_DESTINATION_OPEN_TIMEOUT"
	DirectoryCreate           ErrorCode = "IMPORT_DIRECTORY_CREATE"
	DirectoryCreateNotFound   ErrorCode = "IMPORT_DIRECTORY_CREATE_NOT_FOUND"
	DirectoryCreatePermission ErrorCode = "IMPORT_DIRECTORY_CREATE_PERMISSION_DENIED"
	DirectoryCreateNoSpace    ErrorCode = "IMPORT_DIRECTORY_CREATE_NO_SPACE"
	DirectoryCreateExists     ErrorCode = "IMPORT_DIRECTORY_CREATE_ALREADY_EXISTS"
	DirectoryCreateCancelled  ErrorCode = "IMPORT_DIRECTORY_CREATE_CANCELLED"
	DirectoryCreateTimeout    ErrorCode = "IMPORT_DIRECTORY_CREATE_TIMEOUT"
	CopyWrite                 ErrorCode = "IMPORT_COPY_WRITE"
	CopyWriteNotFound         ErrorCode = "IMPORT_COPY_WRITE_NOT_FOUND"
	CopyWritePermission       ErrorCode = "IMPORT_COPY_WRITE_PERMISSION_DENIED"
	CopyWriteNoSpace          ErrorCode = "IMPORT_COPY_WRITE_NO_SPACE"
	CopyWriteExists           ErrorCode = "IMPORT_COPY_WRITE_ALREADY_EXISTS"
	CopyWriteCancelled        ErrorCode = "IMPORT_COPY_WRITE_CANCELLED"
	CopyWriteTimeout          ErrorCode = "IMPORT_COPY_WRITE_TIMEOUT"
	FileSync                  ErrorCode = "IMPORT_FILE_SYNC"
	FileSyncNotFound          ErrorCode = "IMPORT_FILE_SYNC_NOT_FOUND"
	FileSyncPermission        ErrorCode = "IMPORT_FILE_SYNC_PERMISSION_DENIED"
	FileSyncNoSpace           ErrorCode = "IMPORT_FILE_SYNC_NO_SPACE"
	FileSyncExists            ErrorCode = "IMPORT_FILE_SYNC_ALREADY_EXISTS"
	FileSyncCancelled         ErrorCode = "IMPORT_FILE_SYNC_CANCELLED"
	FileSyncTimeout           ErrorCode = "IMPORT_FILE_SYNC_TIMEOUT"
	FileClose                 ErrorCode = "IMPORT_FILE_CLOSE"
	FileCloseNotFound         ErrorCode = "IMPORT_FILE_CLOSE_NOT_FOUND"
	FileClosePermission       ErrorCode = "IMPORT_FILE_CLOSE_PERMISSION_DENIED"
	FileCloseNoSpace          ErrorCode = "IMPORT_FILE_CLOSE_NO_SPACE"
	FileCloseExists           ErrorCode = "IMPORT_FILE_CLOSE_ALREADY_EXISTS"
	FileCloseCancelled        ErrorCode = "IMPORT_FILE_CLOSE_CANCELLED"
	FileCloseTimeout          ErrorCode = "IMPORT_FILE_CLOSE_TIMEOUT"
	TimestampWrite            ErrorCode = "IMPORT_TIMESTAMP_WRITE"
	TimestampWriteNotFound    ErrorCode = "IMPORT_TIMESTAMP_WRITE_NOT_FOUND"
	TimestampWritePermission  ErrorCode = "IMPORT_TIMESTAMP_WRITE_PERMISSION_DENIED"
	TimestampWriteNoSpace     ErrorCode = "IMPORT_TIMESTAMP_WRITE_NO_SPACE"
	TimestampWriteExists      ErrorCode = "IMPORT_TIMESTAMP_WRITE_ALREADY_EXISTS"
	TimestampWriteCancelled   ErrorCode = "IMPORT_TIMESTAMP_WRITE_CANCELLED"
	TimestampWriteTimeout     ErrorCode = "IMPORT_TIMESTAMP_WRITE_TIMEOUT"
	PublishLink               ErrorCode = "IMPORT_PUBLISH_LINK"
	PublishLinkNotFound       ErrorCode = "IMPORT_PUBLISH_LINK_NOT_FOUND"
	PublishLinkPermission     ErrorCode = "IMPORT_PUBLISH_LINK_PERMISSION_DENIED"
	PublishLinkNoSpace        ErrorCode = "IMPORT_PUBLISH_LINK_NO_SPACE"
	PublishLinkExists         ErrorCode = "IMPORT_PUBLISH_LINK_ALREADY_EXISTS"
	PublishLinkCancelled      ErrorCode = "IMPORT_PUBLISH_LINK_CANCELLED"
	PublishLinkTimeout        ErrorCode = "IMPORT_PUBLISH_LINK_TIMEOUT"
	PublishRename             ErrorCode = "IMPORT_PUBLISH_RENAME"
	PublishRenameNotFound     ErrorCode = "IMPORT_PUBLISH_RENAME_NOT_FOUND"
	PublishRenamePermission   ErrorCode = "IMPORT_PUBLISH_RENAME_PERMISSION_DENIED"
	PublishRenameNoSpace      ErrorCode = "IMPORT_PUBLISH_RENAME_NO_SPACE"
	PublishRenameExists       ErrorCode = "IMPORT_PUBLISH_RENAME_ALREADY_EXISTS"
	PublishRenameCancelled    ErrorCode = "IMPORT_PUBLISH_RENAME_CANCELLED"
	PublishRenameTimeout      ErrorCode = "IMPORT_PUBLISH_RENAME_TIMEOUT"
	TemporaryStat             ErrorCode = "IMPORT_TEMPORARY_STAT"
	TemporaryStatNotFound     ErrorCode = "IMPORT_TEMPORARY_STAT_NOT_FOUND"
	TemporaryStatPermission   ErrorCode = "IMPORT_TEMPORARY_STAT_PERMISSION_DENIED"
	TemporaryStatNoSpace      ErrorCode = "IMPORT_TEMPORARY_STAT_NO_SPACE"
	TemporaryStatExists       ErrorCode = "IMPORT_TEMPORARY_STAT_ALREADY_EXISTS"
	TemporaryStatCancelled    ErrorCode = "IMPORT_TEMPORARY_STAT_CANCELLED"
	TemporaryStatTimeout      ErrorCode = "IMPORT_TEMPORARY_STAT_TIMEOUT"
	TemporaryRemove           ErrorCode = "IMPORT_TEMPORARY_REMOVE"
	TemporaryRemoveNotFound   ErrorCode = "IMPORT_TEMPORARY_REMOVE_NOT_FOUND"
	TemporaryRemovePermission ErrorCode = "IMPORT_TEMPORARY_REMOVE_PERMISSION_DENIED"
	TemporaryRemoveNoSpace    ErrorCode = "IMPORT_TEMPORARY_REMOVE_NO_SPACE"
	TemporaryRemoveExists     ErrorCode = "IMPORT_TEMPORARY_REMOVE_ALREADY_EXISTS"
	TemporaryRemoveCancelled  ErrorCode = "IMPORT_TEMPORARY_REMOVE_CANCELLED"
	TemporaryRemoveTimeout    ErrorCode = "IMPORT_TEMPORARY_REMOVE_TIMEOUT"
	SourceRemove              ErrorCode = "IMPORT_SOURCE_REMOVE"
	SourceRemoveNotFound      ErrorCode = "IMPORT_SOURCE_REMOVE_NOT_FOUND"
	SourceRemovePermission    ErrorCode = "IMPORT_SOURCE_REMOVE_PERMISSION_DENIED"
	SourceRemoveNoSpace       ErrorCode = "IMPORT_SOURCE_REMOVE_NO_SPACE"
	SourceRemoveExists        ErrorCode = "IMPORT_SOURCE_REMOVE_ALREADY_EXISTS"
	SourceRemoveCancelled     ErrorCode = "IMPORT_SOURCE_REMOVE_CANCELLED"
	SourceRemoveTimeout       ErrorCode = "IMPORT_SOURCE_REMOVE_TIMEOUT"
	DirectorySync             ErrorCode = "IMPORT_DIRECTORY_SYNC"
	DirectorySyncNotFound     ErrorCode = "IMPORT_DIRECTORY_SYNC_NOT_FOUND"
	DirectorySyncPermission   ErrorCode = "IMPORT_DIRECTORY_SYNC_PERMISSION_DENIED"
	DirectorySyncNoSpace      ErrorCode = "IMPORT_DIRECTORY_SYNC_NO_SPACE"
	DirectorySyncExists       ErrorCode = "IMPORT_DIRECTORY_SYNC_ALREADY_EXISTS"
	DirectorySyncCancelled    ErrorCode = "IMPORT_DIRECTORY_SYNC_CANCELLED"
	DirectorySyncTimeout      ErrorCode = "IMPORT_DIRECTORY_SYNC_TIMEOUT"
	StatePersist              ErrorCode = "IMPORT_STATE_PERSIST"
	StatePersistNotFound      ErrorCode = "IMPORT_STATE_PERSIST_NOT_FOUND"
	StatePersistPermission    ErrorCode = "IMPORT_STATE_PERSIST_PERMISSION_DENIED"
	StatePersistNoSpace       ErrorCode = "IMPORT_STATE_PERSIST_NO_SPACE"
	StatePersistExists        ErrorCode = "IMPORT_STATE_PERSIST_ALREADY_EXISTS"
	StatePersistCancelled     ErrorCode = "IMPORT_STATE_PERSIST_CANCELLED"
	StatePersistTimeout       ErrorCode = "IMPORT_STATE_PERSIST_TIMEOUT"
	RollbackCleanup           ErrorCode = "IMPORT_ROLLBACK_CLEANUP"
	RollbackCleanupNotFound   ErrorCode = "IMPORT_ROLLBACK_CLEANUP_NOT_FOUND"
	RollbackCleanupPermission ErrorCode = "IMPORT_ROLLBACK_CLEANUP_PERMISSION_DENIED"
	RollbackCleanupNoSpace    ErrorCode = "IMPORT_ROLLBACK_CLEANUP_NO_SPACE"
	RollbackCleanupExists     ErrorCode = "IMPORT_ROLLBACK_CLEANUP_ALREADY_EXISTS"
	RollbackCleanupCancelled  ErrorCode = "IMPORT_ROLLBACK_CLEANUP_CANCELLED"
	RollbackCleanupTimeout    ErrorCode = "IMPORT_ROLLBACK_CLEANUP_TIMEOUT"
	MetadataRead              ErrorCode = "IMPORT_METADATA_READ"
	MetadataReadNotFound      ErrorCode = "IMPORT_METADATA_READ_NOT_FOUND"
	MetadataReadPermission    ErrorCode = "IMPORT_METADATA_READ_PERMISSION_DENIED"
	MetadataReadNoSpace       ErrorCode = "IMPORT_METADATA_READ_NO_SPACE"
	MetadataReadExists        ErrorCode = "IMPORT_METADATA_READ_ALREADY_EXISTS"
	MetadataReadCancelled     ErrorCode = "IMPORT_METADATA_READ_CANCELLED"
	MetadataReadTimeout       ErrorCode = "IMPORT_METADATA_READ_TIMEOUT"
	MetadataWrite             ErrorCode = "IMPORT_METADATA_WRITE"
	MetadataWriteNotFound     ErrorCode = "IMPORT_METADATA_WRITE_NOT_FOUND"
	MetadataWritePermission   ErrorCode = "IMPORT_METADATA_WRITE_PERMISSION_DENIED"
	MetadataWriteNoSpace      ErrorCode = "IMPORT_METADATA_WRITE_NO_SPACE"
	MetadataWriteExists       ErrorCode = "IMPORT_METADATA_WRITE_ALREADY_EXISTS"
	MetadataWriteCancelled    ErrorCode = "IMPORT_METADATA_WRITE_CANCELLED"
	MetadataWriteTimeout      ErrorCode = "IMPORT_METADATA_WRITE_TIMEOUT"
	DestinationStat           ErrorCode = "IMPORT_DESTINATION_STAT"
	DestinationStatNotFound   ErrorCode = "IMPORT_DESTINATION_STAT_NOT_FOUND"
	DestinationStatPermission ErrorCode = "IMPORT_DESTINATION_STAT_PERMISSION_DENIED"
	DestinationStatNoSpace    ErrorCode = "IMPORT_DESTINATION_STAT_NO_SPACE"
	DestinationStatExists     ErrorCode = "IMPORT_DESTINATION_STAT_ALREADY_EXISTS"
	DestinationStatCancelled  ErrorCode = "IMPORT_DESTINATION_STAT_CANCELLED"
	DestinationStatTimeout    ErrorCode = "IMPORT_DESTINATION_STAT_TIMEOUT"
	IdentityRecord            ErrorCode = "IMPORT_IDENTITY_RECORD"
	IdentityRecordNotFound    ErrorCode = "IMPORT_IDENTITY_RECORD_NOT_FOUND"
	IdentityRecordPermission  ErrorCode = "IMPORT_IDENTITY_RECORD_PERMISSION_DENIED"
	IdentityRecordNoSpace     ErrorCode = "IMPORT_IDENTITY_RECORD_NO_SPACE"
	IdentityRecordExists      ErrorCode = "IMPORT_IDENTITY_RECORD_ALREADY_EXISTS"
	IdentityRecordCancelled   ErrorCode = "IMPORT_IDENTITY_RECORD_CANCELLED"
	IdentityRecordTimeout     ErrorCode = "IMPORT_IDENTITY_RECORD_TIMEOUT"
)

type Definition struct {
	Code        ErrorCode `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
}

var definitions = map[ErrorCode]Definition{
	DateEditFailed:            {DateEditFailed, "Falha ao alterar data", "Não foi possível gravar a data; arquivo preservado para revisão."},
	DateEditChanged:           {DateEditChanged, "Origem alterada", "O arquivo mudou durante a edição de data."},
	DateEditRecovery:          {DateEditRecovery, "Edição interrompida", "A edição de data precisa de revisão antes de continuar."},
	ImportReview:              {ImportReview, "Revise os destinos", "A seleção mudou após editar metadados; revise os destinos novamente."},
	LayoutUnregistered:        {LayoutUnregistered, "Arquivo sem registro", "Arquivo preservado; origem ou organização anterior não pode ser confirmada."},
	LayoutCatalog:             {LayoutCatalog, "Falha no catálogo", "Não foi possível persistir ou ler a organização."},
	LayoutChanged:             {LayoutChanged, "Arquivo registrado alterado", "A reorganização exige revisão do arquivo registrado."},
	LayoutCollision:           {LayoutCollision, "Colisão na reorganização", "O destino já existe; nenhum arquivo será sobrescrito."},
	LayoutMove:                {LayoutMove, "Falha na reorganização", "A movimentação registrada pode ser retomada."},
	LayoutBusy:                {LayoutBusy, "Grupo ocupado", "Aguarde a importação ou retome a reorganização pendente."},
	ContentRead:               {ContentRead, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. "},
	ContentReadNotFound:       {ContentReadNotFound, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. Arquivo ou diretório não encontrado."},
	ContentReadPermission:     {ContentReadPermission, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. Permissão negada."},
	ContentReadNoSpace:        {ContentReadNoSpace, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. Espaço insuficiente."},
	ContentReadExists:         {ContentReadExists, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. Arquivo existente."},
	ContentReadCancelled:      {ContentReadCancelled, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. Operação cancelada."},
	ContentReadTimeout:        {ContentReadTimeout, "Falha ao ler conteúdo", "Não foi possível ler o conteúdo do arquivo. Tempo limite excedido."},
	UnexpectedError:           {UnexpectedError, "Falha inesperada", "Ocorreu uma falha de importação não classificada."},
	LegacyError:               {LegacyError, "Registro antigo", "Este registro antigo não possui código de erro."},
	InvalidPath:               {InvalidPath, "Caminho inválido", "O caminho não é seguro ou está fora dos diretórios permitidos."},
	InvalidOptions:            {InvalidOptions, "Opções inválidas", "As opções de organização são inválidas."},
	InvalidDate:               {InvalidDate, "Data inválida", "A data de importação é inválida."},
	FileUnavailable:           {FileUnavailable, "Arquivo indisponível", "O arquivo está ausente ou em processamento."},
	CameraConflict:            {CameraConflict, "Conflito de câmeras", "Existem câmeras divergentes na associação."},
	UnsupportedFormat:         {UnsupportedFormat, "Formato desconhecido", "O formato não pode ser importado."},
	DestinationCollision:      {DestinationCollision, "Destinos repetidos", "Dois arquivos possuem o mesmo destino."},
	SourceMissing:             {SourceMissing, "Origem ausente", "A origem está ausente e a recuperação exige revisão."},
	SourceChanged:             {SourceChanged, "Origem alterada", "O arquivo mudou desde a revisão; a origem foi preservada."},
	Interrupted:               {Interrupted, "Importação interrompida", "A tentativa foi interrompida e exige nova revisão."},
	DestinationExists:         {DestinationExists, "Destino existente", "Já existe um arquivo no destino; nada foi sobrescrito."},
	RecoveryMismatch:          {RecoveryMismatch, "Recuperação divergente", "O destino não corresponde ao registro de recuperação."},
	ContentMismatch:           {ContentMismatch, "Conteúdo divergente", "O conteúdo mudou durante a importação."},
	CopyMismatch:              {CopyMismatch, "Cópia divergente", "A cópia não corresponde ao conteúdo original."},
	TemporaryInvalid:          {TemporaryInvalid, "Temporário inválido", "O temporário não é um arquivo regular."},
	TemporaryMismatch:         {TemporaryMismatch, "Temporário divergente", "O temporário foi preservado para revisão."},
	RollbackSourceInvalid:     {RollbackSourceInvalid, "Rollback sem origem validada", "Não foi possível validar a origem para desfazer a tentativa."},
	RollbackUnowned:           {RollbackUnowned, "Arquivo sem identidade", "O resíduo não tem identidade registrada e foi preservado."},
	RollbackIdentity:          {RollbackIdentity, "Identidade divergente", "A identidade do resíduo mudou; o arquivo foi preservado."},
	MetadataUnsupported:       {MetadataUnsupported, "Metadados sem suporte", "O formato não aceita gravação da data."},
	MetadataInvalid:           {MetadataInvalid, "Metadados inválidos", "A leitura retornou metadados inválidos."},
	MetadataMismatch:          {MetadataMismatch, "Data não confirmada", "A data gravada não pôde ser verificada."},
	SourceOpen:                {SourceOpen, "Falha ao abrir a origem", "Não foi possível abrir a origem."},
	SourceOpenNotFound:        {SourceOpenNotFound, "Falha ao abrir a origem", "Não foi possível abrir a origem. Arquivo ou diretório não encontrado."},
	SourceOpenPermission:      {SourceOpenPermission, "Falha ao abrir a origem", "Não foi possível abrir a origem. Permissão negada."},
	SourceOpenNoSpace:         {SourceOpenNoSpace, "Falha ao abrir a origem", "Não foi possível abrir a origem. Espaço insuficiente no destino."},
	SourceOpenExists:          {SourceOpenExists, "Falha ao abrir a origem", "Não foi possível abrir a origem. O destino já existe."},
	SourceOpenCancelled:       {SourceOpenCancelled, "Falha ao abrir a origem", "Não foi possível abrir a origem. A operação foi cancelada."},
	SourceOpenTimeout:         {SourceOpenTimeout, "Falha ao abrir a origem", "Não foi possível abrir a origem. A operação excedeu o tempo limite."},
	SourceStat:                {SourceStat, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem."},
	SourceStatNotFound:        {SourceStatNotFound, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem. Arquivo ou diretório não encontrado."},
	SourceStatPermission:      {SourceStatPermission, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem. Permissão negada."},
	SourceStatNoSpace:         {SourceStatNoSpace, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem. Espaço insuficiente no destino."},
	SourceStatExists:          {SourceStatExists, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem. O destino já existe."},
	SourceStatCancelled:       {SourceStatCancelled, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem. A operação foi cancelada."},
	SourceStatTimeout:         {SourceStatTimeout, "Falha ao inspecionar a origem", "Não foi possível inspecionar a origem. A operação excedeu o tempo limite."},
	HashRead:                  {HashRead, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação."},
	HashReadNotFound:          {HashReadNotFound, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação. Arquivo ou diretório não encontrado."},
	HashReadPermission:        {HashReadPermission, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação. Permissão negada."},
	HashReadNoSpace:           {HashReadNoSpace, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação. Espaço insuficiente no destino."},
	HashReadExists:            {HashReadExists, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação. O destino já existe."},
	HashReadCancelled:         {HashReadCancelled, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação. A operação foi cancelada."},
	HashReadTimeout:           {HashReadTimeout, "Falha ao ler conteúdo para verificação", "Não foi possível ler conteúdo para verificação. A operação excedeu o tempo limite."},
	DestinationOpen:           {DestinationOpen, "Falha ao criar o destino", "Não foi possível criar o destino."},
	DestinationOpenNotFound:   {DestinationOpenNotFound, "Falha ao criar o destino", "Não foi possível criar o destino. Arquivo ou diretório não encontrado."},
	DestinationOpenPermission: {DestinationOpenPermission, "Falha ao criar o destino", "Não foi possível criar o destino. Permissão negada."},
	DestinationOpenNoSpace:    {DestinationOpenNoSpace, "Falha ao criar o destino", "Não foi possível criar o destino. Espaço insuficiente no destino."},
	DestinationOpenExists:     {DestinationOpenExists, "Falha ao criar o destino", "Não foi possível criar o destino. O destino já existe."},
	DestinationOpenCancelled:  {DestinationOpenCancelled, "Falha ao criar o destino", "Não foi possível criar o destino. A operação foi cancelada."},
	DestinationOpenTimeout:    {DestinationOpenTimeout, "Falha ao criar o destino", "Não foi possível criar o destino. A operação excedeu o tempo limite."},
	DirectoryCreate:           {DirectoryCreate, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino."},
	DirectoryCreateNotFound:   {DirectoryCreateNotFound, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino. Arquivo ou diretório não encontrado."},
	DirectoryCreatePermission: {DirectoryCreatePermission, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino. Permissão negada."},
	DirectoryCreateNoSpace:    {DirectoryCreateNoSpace, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino. Espaço insuficiente no destino."},
	DirectoryCreateExists:     {DirectoryCreateExists, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino. O destino já existe."},
	DirectoryCreateCancelled:  {DirectoryCreateCancelled, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino. A operação foi cancelada."},
	DirectoryCreateTimeout:    {DirectoryCreateTimeout, "Falha ao criar a pasta de destino", "Não foi possível criar a pasta de destino. A operação excedeu o tempo limite."},
	CopyWrite:                 {CopyWrite, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo."},
	CopyWriteNotFound:         {CopyWriteNotFound, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo. Arquivo ou diretório não encontrado."},
	CopyWritePermission:       {CopyWritePermission, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo. Permissão negada."},
	CopyWriteNoSpace:          {CopyWriteNoSpace, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo. Espaço insuficiente no destino."},
	CopyWriteExists:           {CopyWriteExists, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo. O destino já existe."},
	CopyWriteCancelled:        {CopyWriteCancelled, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo. A operação foi cancelada."},
	CopyWriteTimeout:          {CopyWriteTimeout, "Falha ao copiar o conteúdo", "Não foi possível copiar o conteúdo. A operação excedeu o tempo limite."},
	FileSync:                  {FileSync, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo."},
	FileSyncNotFound:          {FileSyncNotFound, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo. Arquivo ou diretório não encontrado."},
	FileSyncPermission:        {FileSyncPermission, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo. Permissão negada."},
	FileSyncNoSpace:           {FileSyncNoSpace, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo. Espaço insuficiente no destino."},
	FileSyncExists:            {FileSyncExists, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo. O destino já existe."},
	FileSyncCancelled:         {FileSyncCancelled, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo. A operação foi cancelada."},
	FileSyncTimeout:           {FileSyncTimeout, "Falha ao sincronizar o arquivo", "Não foi possível sincronizar o arquivo. A operação excedeu o tempo limite."},
	FileClose:                 {FileClose, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo."},
	FileCloseNotFound:         {FileCloseNotFound, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo. Arquivo ou diretório não encontrado."},
	FileClosePermission:       {FileClosePermission, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo. Permissão negada."},
	FileCloseNoSpace:          {FileCloseNoSpace, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo. Espaço insuficiente no destino."},
	FileCloseExists:           {FileCloseExists, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo. O destino já existe."},
	FileCloseCancelled:        {FileCloseCancelled, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo. A operação foi cancelada."},
	FileCloseTimeout:          {FileCloseTimeout, "Falha ao fechar o arquivo", "Não foi possível fechar o arquivo. A operação excedeu o tempo limite."},
	TimestampWrite:            {TimestampWrite, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação."},
	TimestampWriteNotFound:    {TimestampWriteNotFound, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação. Arquivo ou diretório não encontrado."},
	TimestampWritePermission:  {TimestampWritePermission, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação. Permissão negada."},
	TimestampWriteNoSpace:     {TimestampWriteNoSpace, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação. Espaço insuficiente no destino."},
	TimestampWriteExists:      {TimestampWriteExists, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação. O destino já existe."},
	TimestampWriteCancelled:   {TimestampWriteCancelled, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação. A operação foi cancelada."},
	TimestampWriteTimeout:     {TimestampWriteTimeout, "Falha ao preservar a data de modificação", "Não foi possível preservar a data de modificação. A operação excedeu o tempo limite."},
	PublishLink:               {PublishLink, "Falha ao publicar por hard link", "Não foi possível publicar por hard link."},
	PublishLinkNotFound:       {PublishLinkNotFound, "Falha ao publicar por hard link", "Não foi possível publicar por hard link. Arquivo ou diretório não encontrado."},
	PublishLinkPermission:     {PublishLinkPermission, "Falha ao publicar por hard link", "Não foi possível publicar por hard link. Permissão negada."},
	PublishLinkNoSpace:        {PublishLinkNoSpace, "Falha ao publicar por hard link", "Não foi possível publicar por hard link. Espaço insuficiente no destino."},
	PublishLinkExists:         {PublishLinkExists, "Falha ao publicar por hard link", "Não foi possível publicar por hard link. O destino já existe."},
	PublishLinkCancelled:      {PublishLinkCancelled, "Falha ao publicar por hard link", "Não foi possível publicar por hard link. A operação foi cancelada."},
	PublishLinkTimeout:        {PublishLinkTimeout, "Falha ao publicar por hard link", "Não foi possível publicar por hard link. A operação excedeu o tempo limite."},
	PublishRename:             {PublishRename, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação."},
	PublishRenameNotFound:     {PublishRenameNotFound, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação. Arquivo ou diretório não encontrado."},
	PublishRenamePermission:   {PublishRenamePermission, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação. Permissão negada."},
	PublishRenameNoSpace:      {PublishRenameNoSpace, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação. Espaço insuficiente no destino."},
	PublishRenameExists:       {PublishRenameExists, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação. O destino já existe."},
	PublishRenameCancelled:    {PublishRenameCancelled, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação. A operação foi cancelada."},
	PublishRenameTimeout:      {PublishRenameTimeout, "Falha ao publicar por renomeação", "Não foi possível publicar por renomeação. A operação excedeu o tempo limite."},
	TemporaryStat:             {TemporaryStat, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário."},
	TemporaryStatNotFound:     {TemporaryStatNotFound, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário. Arquivo ou diretório não encontrado."},
	TemporaryStatPermission:   {TemporaryStatPermission, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário. Permissão negada."},
	TemporaryStatNoSpace:      {TemporaryStatNoSpace, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário. Espaço insuficiente no destino."},
	TemporaryStatExists:       {TemporaryStatExists, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário. O destino já existe."},
	TemporaryStatCancelled:    {TemporaryStatCancelled, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário. A operação foi cancelada."},
	TemporaryStatTimeout:      {TemporaryStatTimeout, "Falha ao inspecionar o temporário", "Não foi possível inspecionar o temporário. A operação excedeu o tempo limite."},
	TemporaryRemove:           {TemporaryRemove, "Falha ao remover o temporário", "Não foi possível remover o temporário."},
	TemporaryRemoveNotFound:   {TemporaryRemoveNotFound, "Falha ao remover o temporário", "Não foi possível remover o temporário. Arquivo ou diretório não encontrado."},
	TemporaryRemovePermission: {TemporaryRemovePermission, "Falha ao remover o temporário", "Não foi possível remover o temporário. Permissão negada."},
	TemporaryRemoveNoSpace:    {TemporaryRemoveNoSpace, "Falha ao remover o temporário", "Não foi possível remover o temporário. Espaço insuficiente no destino."},
	TemporaryRemoveExists:     {TemporaryRemoveExists, "Falha ao remover o temporário", "Não foi possível remover o temporário. O destino já existe."},
	TemporaryRemoveCancelled:  {TemporaryRemoveCancelled, "Falha ao remover o temporário", "Não foi possível remover o temporário. A operação foi cancelada."},
	TemporaryRemoveTimeout:    {TemporaryRemoveTimeout, "Falha ao remover o temporário", "Não foi possível remover o temporário. A operação excedeu o tempo limite."},
	SourceRemove:              {SourceRemove, "Falha ao remover a origem", "Não foi possível remover a origem."},
	SourceRemoveNotFound:      {SourceRemoveNotFound, "Falha ao remover a origem", "Não foi possível remover a origem. Arquivo ou diretório não encontrado."},
	SourceRemovePermission:    {SourceRemovePermission, "Falha ao remover a origem", "Não foi possível remover a origem. Permissão negada."},
	SourceRemoveNoSpace:       {SourceRemoveNoSpace, "Falha ao remover a origem", "Não foi possível remover a origem. Espaço insuficiente no destino."},
	SourceRemoveExists:        {SourceRemoveExists, "Falha ao remover a origem", "Não foi possível remover a origem. O destino já existe."},
	SourceRemoveCancelled:     {SourceRemoveCancelled, "Falha ao remover a origem", "Não foi possível remover a origem. A operação foi cancelada."},
	SourceRemoveTimeout:       {SourceRemoveTimeout, "Falha ao remover a origem", "Não foi possível remover a origem. A operação excedeu o tempo limite."},
	DirectorySync:             {DirectorySync, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório."},
	DirectorySyncNotFound:     {DirectorySyncNotFound, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório. Arquivo ou diretório não encontrado."},
	DirectorySyncPermission:   {DirectorySyncPermission, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório. Permissão negada."},
	DirectorySyncNoSpace:      {DirectorySyncNoSpace, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório. Espaço insuficiente no destino."},
	DirectorySyncExists:       {DirectorySyncExists, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório. O destino já existe."},
	DirectorySyncCancelled:    {DirectorySyncCancelled, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório. A operação foi cancelada."},
	DirectorySyncTimeout:      {DirectorySyncTimeout, "Falha ao sincronizar o diretório", "Não foi possível sincronizar o diretório. A operação excedeu o tempo limite."},
	StatePersist:              {StatePersist, "Falha ao persistir o estado", "Não foi possível persistir o estado."},
	StatePersistNotFound:      {StatePersistNotFound, "Falha ao persistir o estado", "Não foi possível persistir o estado. Arquivo ou diretório não encontrado."},
	StatePersistPermission:    {StatePersistPermission, "Falha ao persistir o estado", "Não foi possível persistir o estado. Permissão negada."},
	StatePersistNoSpace:       {StatePersistNoSpace, "Falha ao persistir o estado", "Não foi possível persistir o estado. Espaço insuficiente no destino."},
	StatePersistExists:        {StatePersistExists, "Falha ao persistir o estado", "Não foi possível persistir o estado. O destino já existe."},
	StatePersistCancelled:     {StatePersistCancelled, "Falha ao persistir o estado", "Não foi possível persistir o estado. A operação foi cancelada."},
	StatePersistTimeout:       {StatePersistTimeout, "Falha ao persistir o estado", "Não foi possível persistir o estado. A operação excedeu o tempo limite."},
	RollbackCleanup:           {RollbackCleanup, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa."},
	RollbackCleanupNotFound:   {RollbackCleanupNotFound, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa. Arquivo ou diretório não encontrado."},
	RollbackCleanupPermission: {RollbackCleanupPermission, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa. Permissão negada."},
	RollbackCleanupNoSpace:    {RollbackCleanupNoSpace, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa. Espaço insuficiente no destino."},
	RollbackCleanupExists:     {RollbackCleanupExists, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa. O destino já existe."},
	RollbackCleanupCancelled:  {RollbackCleanupCancelled, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa. A operação foi cancelada."},
	RollbackCleanupTimeout:    {RollbackCleanupTimeout, "Falha ao limpar resíduos da tentativa", "Não foi possível limpar resíduos da tentativa. A operação excedeu o tempo limite."},
	MetadataRead:              {MetadataRead, "Falha ao ler os metadados", "Não foi possível ler os metadados."},
	MetadataReadNotFound:      {MetadataReadNotFound, "Falha ao ler os metadados", "Não foi possível ler os metadados. Arquivo ou diretório não encontrado."},
	MetadataReadPermission:    {MetadataReadPermission, "Falha ao ler os metadados", "Não foi possível ler os metadados. Permissão negada."},
	MetadataReadNoSpace:       {MetadataReadNoSpace, "Falha ao ler os metadados", "Não foi possível ler os metadados. Espaço insuficiente no destino."},
	MetadataReadExists:        {MetadataReadExists, "Falha ao ler os metadados", "Não foi possível ler os metadados. O destino já existe."},
	MetadataReadCancelled:     {MetadataReadCancelled, "Falha ao ler os metadados", "Não foi possível ler os metadados. A operação foi cancelada."},
	MetadataReadTimeout:       {MetadataReadTimeout, "Falha ao ler os metadados", "Não foi possível ler os metadados. A operação excedeu o tempo limite."},
	MetadataWrite:             {MetadataWrite, "Falha ao gravar os metadados", "Não foi possível gravar os metadados."},
	MetadataWriteNotFound:     {MetadataWriteNotFound, "Falha ao gravar os metadados", "Não foi possível gravar os metadados. Arquivo ou diretório não encontrado."},
	MetadataWritePermission:   {MetadataWritePermission, "Falha ao gravar os metadados", "Não foi possível gravar os metadados. Permissão negada."},
	MetadataWriteNoSpace:      {MetadataWriteNoSpace, "Falha ao gravar os metadados", "Não foi possível gravar os metadados. Espaço insuficiente no destino."},
	MetadataWriteExists:       {MetadataWriteExists, "Falha ao gravar os metadados", "Não foi possível gravar os metadados. O destino já existe."},
	MetadataWriteCancelled:    {MetadataWriteCancelled, "Falha ao gravar os metadados", "Não foi possível gravar os metadados. A operação foi cancelada."},
	MetadataWriteTimeout:      {MetadataWriteTimeout, "Falha ao gravar os metadados", "Não foi possível gravar os metadados. A operação excedeu o tempo limite."},
	DestinationStat:           {DestinationStat, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino."},
	DestinationStatNotFound:   {DestinationStatNotFound, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino. Arquivo ou diretório não encontrado."},
	DestinationStatPermission: {DestinationStatPermission, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino. Permissão negada."},
	DestinationStatNoSpace:    {DestinationStatNoSpace, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino. Espaço insuficiente no destino."},
	DestinationStatExists:     {DestinationStatExists, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino. O destino já existe."},
	DestinationStatCancelled:  {DestinationStatCancelled, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino. A operação foi cancelada."},
	DestinationStatTimeout:    {DestinationStatTimeout, "Falha ao inspecionar o destino", "Não foi possível inspecionar o destino. A operação excedeu o tempo limite."},
	IdentityRecord:            {IdentityRecord, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo."},
	IdentityRecordNotFound:    {IdentityRecordNotFound, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo. Arquivo ou diretório não encontrado."},
	IdentityRecordPermission:  {IdentityRecordPermission, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo. Permissão negada."},
	IdentityRecordNoSpace:     {IdentityRecordNoSpace, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo. Espaço insuficiente no destino."},
	IdentityRecordExists:      {IdentityRecordExists, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo. O destino já existe."},
	IdentityRecordCancelled:   {IdentityRecordCancelled, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo. A operação foi cancelada."},
	IdentityRecordTimeout:     {IdentityRecordTimeout, "Falha ao registrar a identidade do arquivo", "Não foi possível registrar a identidade do arquivo. A operação excedeu o tempo limite."},
}

type Error struct {
	Code      ErrorCode
	Operation ErrorCode
	Cause     error
}

func (e *Error) Error() string                 { return e.Cause.Error() }
func (e *Error) Unwrap() error                 { return e.Cause }
func New(code ErrorCode, message string) error { return &Error{code, code, errors.New(message)} }
func Wrap(code ErrorCode, err error) error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		return err
	}
	suffix := ""
	switch {
	case errors.Is(err, context.Canceled):
		suffix = "_CANCELLED"
	case errors.Is(err, context.DeadlineExceeded):
		suffix = "_TIMEOUT"
	case errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound):
		suffix = "_NOT_FOUND"
	case errors.Is(err, os.ErrPermission):
		suffix = "_PERMISSION_DENIED"
	case errors.Is(err, syscall.ENOSPC):
		suffix = "_NO_SPACE"
	case errors.Is(err, os.ErrExist):
		suffix = "_ALREADY_EXISTS"
	}
	specific := ErrorCode(string(code) + suffix)
	if _, ok := definitions[specific]; !ok {
		specific = code
	}
	return &Error{specific, code, err}
}

type Detail struct {
	Definition
	Operation ErrorCode `json:"operation"`
	Technical string    `json:"technical"`
}

func Details(err error) []Detail {
	result := []Detail{}
	var visit func(error)
	visit = func(e error) {
		if e == nil {
			return
		}
		if joined, ok := e.(interface{ Unwrap() []error }); ok {
			for _, child := range joined.Unwrap() {
				visit(child)
			}
			return
		}
		var typed *Error
		if errors.As(e, &typed) {
			d := definitions[typed.Code]
			result = append(result, Detail{d, typed.Operation, e.Error()})
			return
		}
		d := definitions[UnexpectedError]
		result = append(result, Detail{d, UnexpectedError, e.Error()})
	}
	visit(err)
	return result
}
func Legacy(message string) []Detail {
	if message == "" {
		message = "Motivo indisponível para este registro antigo"
	}
	return Details(New(LegacyError, message))
}
func Catalog() []Definition {
	out := make([]Definition, 0, len(definitions))
	for _, d := range definitions {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
