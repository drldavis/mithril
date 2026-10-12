package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/drldavis/mithril/internal/service"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

type ReportImports struct{ service *service.ReportImportService }

func NewReportImports(s *service.ReportImportService) *ReportImports { return &ReportImports{s} }

type reportMultipart struct {
	kind, token string
	metadata    service.ReportUploadMetadata
	files       []service.ReportUploadFile
}

func readReportMultipart(c echo.Context, preview bool) (reportMultipart, error) {
	result := reportMultipart{}
	media, _, err := mime.ParseMediaType(c.Request().Header.Get("Content-Type"))
	if err != nil || media != "multipart/form-data" {
		return result, service.ErrReportMedia
	}
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, service.ReportUploadMaxBytes+(1<<20))
	reader, err := c.Request().MultipartReader()
	if err != nil {
		return result, service.ErrReportInput
	}
	seen := map[string]bool{}
	fileBytes := 0
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) {
				return result, service.ErrReportSize
			}
			return result, service.ErrReportInput
		}
		name := part.FormName()
		limit := int64(65536)
		if name == "files" {
			limit = int64(service.ReportUploadMaxBytes - fileBytes)
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		part.Close()
		if err != nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) {
				return result, service.ErrReportSize
			}
			return result, service.ErrReportInput
		}
		if int64(len(data)) > limit {
			return result, service.ErrReportSize
		}
		if name == "files" {
			if len(result.files) >= 10 || part.FileName() == "" {
				return result, service.ErrReportInput
			}
			fileBytes += len(data)
			result.files = append(result.files, service.ReportUploadFile{Name: part.FileName(), Data: data})
			continue
		}
		if seen[name] {
			return result, service.ErrReportInput
		}
		seen[name] = true
		switch {
		case name == "kind" && preview:
			result.kind = string(data)
		case name == "metadata" && preview:
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&result.metadata) != nil {
				return result, service.ErrReportInput
			}
			var extra any
			if decoder.Decode(&extra) != io.EOF {
				return result, service.ErrReportInput
			}
		case name == "preview_token" && !preview:
			result.token = string(data)
		default:
			return result, service.ErrReportInput
		}
	}
	if len(result.files) == 0 {
		return result, service.ErrReportInput
	}
	return result, nil
}
func (h *ReportImports) Preview(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrUnauthorized
	}
	input, err := readReportMultipart(c, true)
	if err != nil {
		return err
	}
	result, err := h.service.Preview(c.Request().Context(), identity.TenantID, input.kind, input.files, input.metadata)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, result)
}
func (h *ReportImports) Accept(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrUnauthorized
	}
	keyText := c.Request().Header.Get("Idempotency-Key")
	key, err := uuid.Parse(keyText)
	if err != nil || len(keyText) != 36 || strings.ToLower(keyText) != key.String() {
		return service.ErrReportInput
	}
	input, err := readReportMultipart(c, false)
	if err != nil {
		return err
	}
	result, err := h.service.Accept(c.Request().Context(), identity.TenantID, key, input.token, input.files)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusAccepted, result)
}
func (h *ReportImports) Get(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrUnauthorized
	}
	id, err := uuid.Parse(c.Param("import_id"))
	if err != nil {
		return service.ErrReportInput
	}
	result, err := h.service.Get(c.Request().Context(), identity.TenantID, id)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, result)
}
