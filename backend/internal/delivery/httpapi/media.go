package httpapi

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
)

type mediaHandler struct {
	svc *media.Service
}

func (h *mediaHandler) uploadDirect(c *gin.Context) {
	claims := mustClaims(c)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		writeError(c, domain.ValidationError("multipart field 'file' is required: %v", err))
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		writeError(c, domain.ValidationError("open uploaded file: %v", err))
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, media.MaxDirectUploadBytes+1))
	if err != nil {
		writeError(c, err)
		return
	}
	mimeType := fileHeader.Header.Get("Content-Type")
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}

	asset, err := h.svc.UploadDirect(c.Request.Context(), claims.UserID, fileHeader.Filename, mimeType, data)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, asset)
}

func (h *mediaHandler) initUpload(c *gin.Context) {
	claims := mustClaims(c)
	var req media.InitUploadInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	res, err := h.svc.InitPresignedUpload(c.Request.Context(), claims.UserID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

func (h *mediaHandler) completeUpload(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	asset, err := h.svc.CompletePresignedUpload(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, asset)
}

func (h *mediaHandler) getURL(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	urls, err := h.svc.GetClientDownloadURL(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, urls)
}
