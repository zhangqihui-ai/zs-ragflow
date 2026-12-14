package handler

import (
	"strings"

	"ragflow/internal/common"

	"github.com/gin-gonic/gin"
)

// ListWikiIndex serves the Wiki overview and paged sections.
func (h *DatasetArtifactHandler) ListWikiIndex(c *gin.Context) {
	datasetID := c.Param("dataset_id")
	_, tenantID, _ := h.datasetOwner(c, datasetID)
	if tenantID == "" {
		return
	}
	kind := c.Query("kind")
	switch kind {
	case "", "summary", "topic", "entity", "concept":
	default:
		common.RespondError(c, common.CodeArgumentError, "invalid Wiki index section")
		return
	}
	page, pageSize, err := common.ParsePagination(c.Request.URL.Query())
	if err != nil {
		common.RespondError(c, common.CodeArgumentError, err.Error())
		return
	}
	sections, err := h.svc.ListWikiIndex(c.Request.Context(), tenantID, datasetID, kind, strings.TrimSpace(c.Query("keywords")), page, pageSize)
	if err != nil {
		common.RespondError(c, common.CodeDataError, err.Error())
		return
	}
	common.RespondSuccess(c, gin.H{"sections": sections}, "success")
}
