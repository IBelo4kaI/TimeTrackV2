package service

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"path/filepath"
	"strings"
	repo "timetrack/internal/adapter/mysql/sqlc"
	"timetrack/internal/adapter/storage"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

var ErrFileNotFound = errors.New("file not found")

// entityCategorySystemName — раскладка файлов по системным категориям
// (см. миграцию 010_file_category_system_name.sql) в зависимости от
// entity_type, к которому файл привязывается при загрузке. Если категория
// явно не передана в UploadFileParams.CategoryID, используется эта карта.
var entityCategorySystemName = map[string]string{
	"vacation":      "application",
	"business_trip": "application",
	"sick_leave":    "medical",
}

type FileService struct {
	repo    *repo.Queries
	db      *sql.DB
	storage *storage.DiskStorage
}

func NewFileService(db *sql.DB, basePath string) *FileService {
	return &FileService{
		repo:    repo.New(db),
		db:      db,
		storage: storage.NewDiskStorage(basePath),
	}
}

type UploadFileParams struct {
	File       *multipart.FileHeader
	EntityType string
	EntityID   string
	CategoryID string
	UploaderID string
}

func (s *FileService) Upload(ctx context.Context, p UploadFileParams) (repo.GetFileByIDRow, error) {
	if (p.EntityType == "vacation" || p.EntityType == "business_trip") && p.File != nil && p.File.Size > 10*1024*1024 {
		return repo.GetFileByIDRow{}, fiber.NewError(400, "Максимальный размер файла — 10 МБ")
	}
	if p.File == nil {
		return repo.GetFileByIDRow{}, errors.New("file is required")
	}

	if p.EntityType == "business_trip" {
		switch strings.ToLower(filepath.Ext(p.File.Filename)) {
		case ".pdf", ".doc", ".docx", ".jpg", ".jpeg", ".png":
		default:
			return repo.GetFileByIDRow{}, fiber.NewError(400, "Допустимы PDF, DOC, DOCX, JPG, JPEG, PNG")
		}
		if p.EntityID == "" {
			return repo.GetFileByIDRow{}, fiber.NewError(400, "Не указана командировка")
		}
	}
	src, err := p.File.Open()
	if err != nil {
		return repo.GetFileByIDRow{}, fmt.Errorf("open file: %w", err)
	}
	defer src.Close()

	var reader io.Reader = src
	if p.EntityType == "business_trip" {
		reader = io.LimitReader(src, 10*1024*1024+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return repo.GetFileByIDRow{}, fmt.Errorf("read file: %w", err)
	}

	mimeType := p.File.Header.Get("Content-Type")
	if p.EntityType == "business_trip" {
		if len(data) > 10*1024*1024 {
			return repo.GetFileByIDRow{}, fiber.NewError(400, "Максимальный размер файла — 10 МБ")
		}
		mimeType, err = businessTripFileMIME(p.File.Filename, data)
		if err != nil {
			return repo.GetFileByIDRow{}, err
		}
	}
	fileID := uuid.NewString()
	storagePath, checksum, err := s.storage.Save(fileID, p.File.Filename, data)
	if err != nil {
		return repo.GetFileByIDRow{}, fmt.Errorf("save to disk: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.storage.Delete(storagePath)
		return repo.GetFileByIDRow{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	qtx := s.repo.WithTx(tx)

	if p.EntityType == "business_trip" {
		if _, err := qtx.LockBusinessTrip(ctx, p.EntityID); err != nil {
			s.storage.Delete(storagePath)
			return repo.GetFileByIDRow{}, err
		}
	}
	if p.EntityType == "vacation" && p.EntityID != "" {
		_, err := qtx.LockVacation(ctx, p.EntityID)
		if err != nil {
			s.storage.Delete(storagePath)
			return repo.GetFileByIDRow{}, err
		}
		if err := qtx.AddVacationHistory(ctx, repo.AddVacationHistoryParams{VacationID: p.EntityID, ActorID: p.UploaderID, EventType: "file_added", Detail: "Добавлен файл: " + filepath.Base(p.File.Filename)}); err != nil {
			s.storage.Delete(storagePath)
			return repo.GetFileByIDRow{}, err
		}
	}

	categoryID := s.resolveCategoryID(ctx, p.CategoryID, p.EntityType)

	if err = qtx.CreateFile(ctx, repo.CreateFileParams{
		ID:               fileID,
		OriginalName:     filepath.Base(p.File.Filename),
		StoragePath:      storagePath,
		MimeType:         mimeType,
		FileType:         detectFileType(mimeType),
		CategoryID:       categoryID,
		SizeBytes:        p.File.Size,
		Checksum:         checksum,
		UploadedByUserID: p.UploaderID,
	}); err != nil {
		s.storage.Delete(storagePath)
		return repo.GetFileByIDRow{}, fmt.Errorf("create file record: %w", err)
	}

	if p.EntityType != "" && p.EntityID != "" {
		if err = qtx.CreateFileEntityRef(ctx, repo.CreateFileEntityRefParams{
			FileID:     fileID,
			EntityType: p.EntityType,
			EntityID:   p.EntityID,
		}); err != nil {
			s.storage.Delete(storagePath)
			return repo.GetFileByIDRow{}, fmt.Errorf("create entity ref: %w", err)
		}
	}

	if err = tx.Commit(); err != nil {
		s.storage.Delete(storagePath)
		return repo.GetFileByIDRow{}, fmt.Errorf("commit tx: %w", err)
	}

	f, err := s.repo.GetFileByID(ctx, fileID)
	if err != nil {
		return repo.GetFileByIDRow{}, fmt.Errorf("get uploaded file: %w", err)
	}
	return f, nil
}

func (s *FileService) GetFile(ctx context.Context, id string) (repo.GetFileByIDRow, error) {
	f, err := s.repo.GetFileByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return repo.GetFileByIDRow{}, ErrFileNotFound
		}
		return repo.GetFileByIDRow{}, fmt.Errorf("get file: %w", err)
	}
	return f, nil
}

func (s *FileService) Delete(ctx context.Context, id string, actorIDs ...string) error {
	actorID := ""
	if len(actorIDs) > 0 {
		actorID = actorIDs[0]
	}
	f, err := s.repo.GetFileByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFileNotFound
		}
		return fmt.Errorf("get file: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := s.repo.WithTx(tx)
	refs, err := q.ListEntityRefsByFile(ctx, id)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if ref.EntityType != "vacation" {
			continue
		}
		_, err := q.LockVacation(ctx, ref.EntityID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := q.AddVacationHistory(ctx, repo.AddVacationHistoryParams{VacationID: ref.EntityID, ActorID: actorID, EventType: "file_deleted", Detail: "Удалён файл: " + f.OriginalName}); err != nil {
			return err
		}
	}
	if err := q.HardDeleteFile(ctx, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	_ = s.storage.Delete(f.StoragePath)
	return nil
}

// DeleteByEntity удаляет все файлы, привязанные к сущности (файл + запись в
// БД + file_entity_refs каскадом, см. Delete) — вызывается при удалении
// самой сущности (чек/отпуск/больничный), иначе файлы остаются сиротами:
// удаление сущности само по себе file_entity_refs не трогает. Ошибка на
// одном файле не прерывает чистку остальных.
func (s *FileService) DeleteByEntity(ctx context.Context, entityType, entityID string) error {
	files, err := s.repo.ListFilesByEntity(ctx, repo.ListFilesByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
	})
	if err != nil {
		return fmt.Errorf("list files by entity: %w", err)
	}

	var firstErr error
	for _, f := range files {
		if err := s.Delete(ctx, f.ID); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ListByEntity возвращает файлы, привязанные к конкретной сущности.
// year — необязательный фильтр по году загрузки файла (created_at); 0 означает
// «без фильтра», возвращаются файлы за все годы.
func (s *FileService) ListByEntity(ctx context.Context, entityType, entityID string, year int) ([]repo.ListFilesByEntityRow, error) {
	files, err := s.repo.ListFilesByEntity(ctx, repo.ListFilesByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
		Year:       nullYear(year),
	})
	if err != nil {
		return nil, fmt.Errorf("list files by entity: %w", err)
	}
	return files, nil
}

// ListByEntityType возвращает файлы по типу сущности. year — см. ListByEntity.
func (s *FileService) ListByEntityType(ctx context.Context, entityType string, year int) ([]repo.ListFilesByEntityTypeRow, error) {
	files, err := s.repo.ListFilesByEntityType(ctx, repo.ListFilesByEntityTypeParams{
		EntityType: entityType,
		Year:       nullYear(year),
	})
	if err != nil {
		return nil, fmt.Errorf("list files by entity: %w", err)
	}
	return files, nil
}

// ListByEntityTypeForUser — то же, что ListByEntityType, но только файлы,
// привязанные к сущностям пользователя (его отпуск/чек/больничный). Кто
// файл загрузил, значения не имеет; для типов без владельца — пусто.
func (s *FileService) ListByEntityTypeForUser(ctx context.Context, entityType, userID string, year int) ([]repo.ListFilesByEntityTypeRow, error) {
	files, err := s.ListByEntityType(ctx, entityType, year)
	if err != nil {
		return nil, err
	}

	var owned []string
	switch entityType {
	case "business_trip":
		owned, err = s.repo.ListBusinessTripIDsByUser(ctx, userID)
	case "vacation":
		owned, err = s.repo.ListVacationIDsByUser(ctx, userID)
	case "receipt":
		owned, err = s.repo.ListReceiptIDsByUser(ctx, userID)
	case "sick_leave":
		owned, err = s.repo.ListSickLeaveIDsByUser(ctx, userID)
	}
	if err != nil {
		return nil, fmt.Errorf("list owned entities: %w", err)
	}

	ownedSet := make(map[string]struct{}, len(owned))
	for _, id := range owned {
		ownedSet[id] = struct{}{}
	}

	result := make([]repo.ListFilesByEntityTypeRow, 0, len(files))
	for _, f := range files {
		if _, isOwner := ownedSet[f.EntityID]; isOwner {
			result = append(result, f)
		}
	}
	return result, nil
}

// ListByCategory возвращает файлы, привязанные к указанной категории. year — см. ListByEntity.
func (s *FileService) ListByCategory(ctx context.Context, categoryID string, year int) ([]repo.ListFilesByCategoryRow, error) {
	files, err := s.repo.ListFilesByCategory(ctx, repo.ListFilesByCategoryParams{
		CategoryID: sql.NullString{String: categoryID, Valid: true},
		Year:       nullYear(year),
	})
	if err != nil {
		return nil, fmt.Errorf("list files by category: %w", err)
	}
	return files, nil
}

// SetCategory перемещает файл в другую категорию (или убирает из категории, если categoryID пустой).
func (s *FileService) SetCategory(ctx context.Context, fileID, categoryID string) error {
	if _, err := s.repo.GetFileByID(ctx, fileID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFileNotFound
		}
		return fmt.Errorf("get file: %w", err)
	}

	var category sql.NullString
	if categoryID != "" {
		category = sql.NullString{String: categoryID, Valid: true}
	}

	if err := s.repo.UpdateFileCategoryAssignment(ctx, repo.UpdateFileCategoryAssignmentParams{
		CategoryID: category,
		ID:         fileID,
	}); err != nil {
		return fmt.Errorf("update file category: %w", err)
	}
	return nil
}

// resolveCategoryID возвращает категорию для нового файла: явно переданная
// категория в приоритете, иначе — системная категория, сопоставленная с
// entityType (entityCategorySystemName). Если ни то ни другое не подошло
// (например, миграция ещё не накатилась или entityType не размечен),
// файл создаётся без категории — это не фатально.
func (s *FileService) resolveCategoryID(ctx context.Context, explicitCategoryID, entityType string) sql.NullString {
	if explicitCategoryID != "" {
		return sql.NullString{String: explicitCategoryID, Valid: true}
	}

	systemName, ok := entityCategorySystemName[entityType]
	if !ok {
		return sql.NullString{}
	}

	category, err := s.repo.GetFileCategoryBySystemName(ctx, sql.NullString{String: systemName, Valid: true})
	if err != nil {
		return sql.NullString{}
	}
	return sql.NullString{String: category.ID, Valid: true}
}

// --- helpers ---

// nullYear превращает 0 (не указан) в отсутствие фильтра по году.
func nullYear(year int) sql.NullInt64 {
	if year == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(year), Valid: true}
}

func detectFileType(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case mimeType == "application/pdf":
		return "document"
	default:
		return "other"
	}
}

func businessTripFileMIME(name string, data []byte) (string, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		if bytes.HasPrefix(data, []byte("%PDF-")) {
			return "application/pdf", nil
		}
	case ".jpg", ".jpeg":
		if bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
			return "image/jpeg", nil
		}
	case ".png":
		if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
			return "image/png", nil
		}
	case ".doc":
		if bytes.HasPrefix(data, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}) {
			return "application/msword", nil
		}
	case ".docx":
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err == nil {
			var contentTypes, document bool
			for _, file := range archive.File {
				if file.Name == "[Content_Types].xml" {
					contentTypes = true
				}
				if file.Name == "word/document.xml" {
					document = true
				}
			}
			if contentTypes && document {
				return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", nil
			}
		}
	}
	return "", fiber.NewError(400, "Содержимое файла не соответствует разрешённому формату")
}
