package handler

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const maxBodyBytes = 1 << 20

type FavoriteLink struct {
	ID             uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	URL            string     `json:"url" gorm:"not null;uniqueIndex"`
	Title          *string    `json:"title,omitempty"`
	Description    *string    `json:"description,omitempty"`
	Notes          *string    `json:"notes,omitempty"`
	CategoryID     *uint      `json:"category_id"`
	IsFavorite     bool       `json:"is_favorite" gorm:"not null;default:true"`
	Position       int        `json:"position" gorm:"not null;default:0"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	LastAccessedAt *time.Time `json:"last_accessed_at,omitempty"`
}

func (FavoriteLink) TableName() string { return "tools.favorite_links" }

var (
	dbOnce sync.Once
	dbConn *gorm.DB
	dbErr  error
)

func database() (*gorm.DB, error) {
	dbOnce.Do(func() {
		dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
		if dsn == "" {
			dbErr = errors.New("DATABASE_URL is required")
			return
		}
		dbConn, dbErr = gorm.Open(postgres.Open(dsn), &gorm.Config{
			DisableAutomaticPing: true,
			PrepareStmt:          true,
		})
		if dbErr != nil {
			return
		}
		sqlDB, err := dbConn.DB()
		if err != nil {
			dbErr = err
			return
		}
		// Keep the pool small: Vercel may create many short-lived function instances.
		sqlDB.SetMaxOpenConns(5)
		sqlDB.SetMaxIdleConns(2)
		sqlDB.SetConnMaxLifetime(5 * time.Minute)
		sqlDB.SetConnMaxIdleTime(2 * time.Minute)
	})
	return dbConn, dbErr
}

func Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Metode HTTP tidak didukung")
		return
	}
	if !authorized(r) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized", "Bearer token tidak valid atau belum diatur")
		return
	}

	db, err := database()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "Database belum siap; periksa konfigurasi DATABASE_URL")
		return
	}

	switch r.Method {
	case http.MethodGet:
		handleGet(w, r, db)
	case http.MethodPost:
		handleCreate(w, r, db)
	case http.MethodPut, http.MethodPatch:
		handleUpdate(w, r, db)
	case http.MethodDelete:
		handleDelete(w, r, db)
	}
}

func authorized(r *http.Request) bool {
	expected := os.Getenv("API_TOKEN")
	if expected == "" {
		return false
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	return len(provided) == len(expected) && subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func handleGet(w http.ResponseWriter, r *http.Request, db *gorm.DB) {
	ctx := r.Context()
	if rawID := r.URL.Query().Get("id"); rawID != "" {
		id, err := parseID(rawID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_id", "id harus berupa bilangan bulat positif")
			return
		}
		var link FavoriteLink
		err = db.WithContext(ctx).First(&link, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Tautan tidak ditemukan")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Gagal mengambil tautan")
			return
		}
		writeJSON(w, http.StatusOK, link)
		return
	}

	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit harus antara 1 dan 100")
			return
		}
		limit = parsed
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 1000000 {
			writeError(w, http.StatusBadRequest, "invalid_offset", "offset harus antara 0 dan 1000000")
			return
		}
		offset = parsed
	}
	query := db.WithContext(ctx).Model(&FavoriteLink{})
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		pattern := "%" + strings.ReplaceAll(strings.ReplaceAll(q, "\\", "\\\\"), "%", "\\%") + "%"
		query = query.Where("url ILIKE ? ESCAPE '\\' OR COALESCE(title, '') ILIKE ? ESCAPE '\\' OR COALESCE(description, '') ILIKE ? ESCAPE '\\'", pattern, pattern, pattern)
	}
	if raw := r.URL.Query().Get("category_id"); raw != "" {
		id, err := parseID(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_category_id", "category_id harus berupa bilangan bulat positif")
			return
		}
		query = query.Where("category_id = ?", id)
	}
	if raw := r.URL.Query().Get("is_favorite"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_is_favorite", "is_favorite harus true atau false")
			return
		}
		query = query.Where("is_favorite = ?", value)
	}
	var links []FavoriteLink
	if err := query.Order("position ASC").Order("created_at DESC").Limit(limit).Offset(offset).Find(&links).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Gagal mengambil daftar tautan")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": links, "limit": limit, "offset": offset})
}

type createLinkRequest struct {
	URL         string  `json:"url"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Notes       *string `json:"notes"`
	CategoryID  *uint   `json:"category_id"`
	IsFavorite  *bool   `json:"is_favorite"`
	Position    *int    `json:"position"`
}

func handleCreate(w http.ResponseWriter, r *http.Request, db *gorm.DB) {
	var input createLinkRequest
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	input.URL = strings.TrimSpace(input.URL)
	if err := validateURL(input.URL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	link := FavoriteLink{URL: input.URL, Title: input.Title, Description: input.Description, Notes: input.Notes, CategoryID: input.CategoryID, IsFavorite: true}
	if input.IsFavorite != nil {
		link.IsFavorite = *input.IsFavorite
	}
	if input.Position != nil {
		link.Position = *input.Position
	}
	if err := db.WithContext(r.Context()).Create(&link).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			writeError(w, http.StatusConflict, "duplicate_url", "URL tersebut sudah tersimpan")
			return
		}
		writeError(w, http.StatusInternalServerError, "database_error", "Gagal menyimpan tautan")
		return
	}
	writeJSON(w, http.StatusCreated, link)
}

func handleUpdate(w http.ResponseWriter, r *http.Request, db *gorm.DB) {
	id, err := requiredID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	var fields map[string]json.RawMessage
	if err := decodeJSON(w, r, &fields); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(fields) == 0 {
		writeError(w, http.StatusBadRequest, "empty_update", "Berikan setidaknya satu field untuk diubah")
		return
	}
	updates := make(map[string]any, len(fields)+1)
	for key, raw := range fields {
		switch key {
		case "url":
			var value string
			if err := json.Unmarshal(raw, &value); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_field", "url harus berupa teks")
				return
			}
			value = strings.TrimSpace(value)
			if err := validateURL(value); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
				return
			}
			updates[key] = value
		case "title", "description", "notes":
			var value *string
			if string(raw) != "null" {
				var text string
				if err := json.Unmarshal(raw, &text); err != nil {
					writeError(w, http.StatusBadRequest, "invalid_field", key+" harus berupa teks atau null")
					return
				}
				value = &text
			}
			updates[key] = value
		case "category_id":
			if string(raw) == "null" {
				updates[key] = nil
				continue
			}
			var categoryID uint
			if err := json.Unmarshal(raw, &categoryID); err != nil || categoryID == 0 {
				writeError(w, http.StatusBadRequest, "invalid_field", "category_id harus bilangan positif atau null")
				return
			}
			updates[key] = categoryID
		case "is_favorite":
			var value bool
			if err := json.Unmarshal(raw, &value); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_field", "is_favorite harus boolean")
				return
			}
			updates[key] = value
		case "position":
			var value int
			if err := json.Unmarshal(raw, &value); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_field", "position harus bilangan bulat")
				return
			}
			updates[key] = value
		default:
			writeError(w, http.StatusBadRequest, "invalid_field", fmt.Sprintf("field %q tidak dapat diubah", key))
			return
		}
	}
	updates["updated_at"] = time.Now()
	result := db.WithContext(r.Context()).Model(&FavoriteLink{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		if strings.Contains(strings.ToLower(result.Error.Error()), "unique") || strings.Contains(strings.ToLower(result.Error.Error()), "duplicate") {
			writeError(w, http.StatusConflict, "duplicate_url", "URL tersebut sudah tersimpan")
			return
		}
		writeError(w, http.StatusInternalServerError, "database_error", "Gagal memperbarui tautan")
		return
	}
	if result.RowsAffected == 0 {
		var count int64
		db.WithContext(r.Context()).Model(&FavoriteLink{}).Where("id = ?", id).Count(&count)
		if count == 0 {
			writeError(w, http.StatusNotFound, "not_found", "Tautan tidak ditemukan")
			return
		}
	}
	var updated FavoriteLink
	if err := db.WithContext(r.Context()).First(&updated, id).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Tautan diperbarui tetapi gagal dibaca kembali")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func handleDelete(w http.ResponseWriter, r *http.Request, db *gorm.DB) {
	id, err := requiredID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	result := db.WithContext(r.Context()).Delete(&FavoriteLink{}, id)
	if result.Error != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Gagal menghapus tautan")
		return
	}
	if result.RowsAffected == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Tautan tidak ditemukan")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func requiredID(r *http.Request) (uint, error) {
	raw := r.URL.Query().Get("id")
	if raw == "" {
		return 0, errors.New("parameter query id wajib diisi")
	}
	return parseID(raw)
}

func parseID(raw string) (uint, error) {
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 || uint64(uint(value)) != value {
		return 0, errors.New("id harus berupa bilangan bulat positif")
	}
	return uint(value), nil
}

func validateURL(raw string) error {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return errors.New("URL harus berupa alamat HTTP/HTTPS lengkap, misalnya https://example.com")
	}
	return nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body harus berisi satu objek JSON saja")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
