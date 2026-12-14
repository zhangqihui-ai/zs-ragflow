package handler

import (
	"ragflow/internal/common"

	"github.com/gin-gonic/gin"
)

// ListWikiSummaryDocuments lists documents and summary status for the Wiki tab.
func (h *DatasetArtifactHandler) ListWikiSummaryDocuments(c *gin.Context) {
	datasetID := c.Param("dataset_id")
	_, tenantID, _ := h.datasetOwner(c, datasetID)
	if tenantID == "" {
		return
	}
	page, pageSize, err := common.ParsePagination(c.Request.URL.Query())
	if err != nil {
		common.RespondError(c, common.CodeArgumentError, err.Error())
		return
	}
	items, total, err := h.svc.ListWikiSummaryDocuments(c.Request.Context(), tenantID, datasetID, c.Query("keywords"), page, pageSize)
	if err != nil {
		common.RespondError(c, common.CodeDataError, "failed to list Wiki summaries")
		return
	}
	common.RespondSuccess(c, gin.H{"items": items, "total": total}, "success")
}

// GetWikiDocumentSummary returns the summary of one active document.
func (h *DatasetArtifactHandler) GetWikiDocumentSummary(c *gin.Context) {
	datasetID, documentID := c.Param("dataset_id"), c.Param("document_id")
	_, tenantID, _ := h.datasetOwner(c, datasetID)
	if tenantID == "" || !checkWikiDocument(c, datasetID, documentID) {
		return
	}
	summary, err := h.svc.GetWikiDocumentSummary(c.Request.Context(), tenantID, datasetID, documentID)
	if err != nil {
		common.RespondError(c, common.CodeDataError, "failed to load Wiki summary")
		return
	}
	common.RespondSuccess(c, summary, "success")
}
