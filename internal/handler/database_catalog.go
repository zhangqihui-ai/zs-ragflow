package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"ragflow/internal/common"
	"ragflow/internal/service"
)

func (h *ConnectorHandler) DatabaseCatalog(c *gin.Context) {
	id := c.Param("connector_id")
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodPatch {
		var req service.CatalogEdit
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20)
		if err := c.ShouldBindJSON(&req); err != nil {
			common.RespondError(c, common.CodeDataError, "结构参数不正确或超过大小限制")
			return
		}
		if err := service.SaveDatabaseSchema(ctx, id, req); err != nil {
			common.RespondError(c, common.CodeDataError, err.Error())
			return
		}
		common.RespondSuccess(c, true, "success")
		return
	}
	view, err := service.DatabaseSchema(ctx, id, c.Query("refresh") == "1")
	if err != nil {
		common.RespondError(c, common.CodeDataError, err.Error())
		return
	}
	common.RespondSuccess(c, view, "success")
}
func (h *ConnectorHandler) DatabaseRows(c *gin.Context) {
	for k := range c.Request.URL.Query() {
		switch k {
		case "table", "page", "page_size", "version", "word":
		default:
			common.RespondError(c, common.CodeDataError, "无效的预览参数")
			return
		}
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	version, err := strconv.ParseInt(c.Query("version"), 10, 64)
	if err != nil {
		common.RespondError(c, common.CodeDataError, "请刷新结构版本")
		return
	}
	out, err := service.DatabaseRows(c.Request.Context(), c.Param("connector_id"), c.Query("table"), c.Query("word"), page, size, version)
	if errors.Is(err, service.ErrPreviewVersion) {
		common.Respond(c, http.StatusConflict, common.CodeConflict, nil, err.Error())
		return
	}
	if err != nil {
		common.RespondError(c, common.CodeDataError, err.Error())
		return
	}
	common.RespondSuccess(c, out, "success")
}
