package controller

import (
	"net/http"
	"os"
	"strconv"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func GetImageGenerationContent(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.Status(http.StatusNotFound)
		return
	}

	record, err := model.GetImageGenerationByID(id)
	if err != nil || record == nil {
		c.Status(http.StatusNotFound)
		return
	}

	expires, err := strconv.ParseInt(c.Query("expires"), 10, 64)
	if err != nil || !model.ValidateImageGenerationContentSignature(record, expires, c.Query("signature")) {
		c.Status(http.StatusUnauthorized)
		return
	}
	if record.Status != model.ImageGenerationStatusSuccess || record.FilePath == "" {
		c.Status(http.StatusGone)
		return
	}

	absolutePath := service.GetImageGenerationAbsolutePath(record)
	if absolutePath == "" {
		c.Status(http.StatusGone)
		return
	}
	if stat, err := os.Stat(absolutePath); err != nil || !stat.Mode().IsRegular() {
		c.Status(http.StatusGone)
		return
	}

	servePath := absolutePath
	contentType := record.MimeType
	if thumbParam := c.Query("thumb"); thumbParam == "1" || thumbParam == "true" {
		if thumbPath, thumbMime, ok := service.GetOrCreateImageGenerationThumbnail(c.Request.Context(), absolutePath); ok {
			servePath = thumbPath
			contentType = thumbMime
		}
	}

	if contentType != "" {
		c.Header("Content-Type", contentType)
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Cache-Control", "private, max-age=86400, immutable")
	c.File(servePath)
}
