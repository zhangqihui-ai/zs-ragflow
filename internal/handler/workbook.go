package handler

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"ragflow/internal/common"
	"ragflow/internal/service"
	"time"
)

func Workbook(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	var r service.BookRequest
	var u service.WorkbookUpload
	id := c.Param("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.WorkbookLimit+1<<20)
	if c.Request.Method == "POST" {
		if c.ContentType() == "multipart/form-data" {
			if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
				common.RespondError(c, common.CodeDataError, "请上传 12 MiB 以内的文件")
				return
			}
			defer c.Request.MultipartForm.RemoveAll()
			file, h, err := c.Request.FormFile("file")
			if err != nil {
				common.RespondError(c, common.CodeDataError, "请选择文件")
				return
			}
			defer file.Close()
			u.Name = h.Filename
			u.Data, err = io.ReadAll(file)
			if err != nil || len(u.Data) > service.WorkbookLimit || json.Unmarshal([]byte(c.PostForm("request")), &r) != nil {
				common.RespondError(c, common.CodeDataError, "文件过大或请求无效")
				return
			}
		} else if c.ShouldBindJSON(&r) != nil {
			common.RespondError(c, common.CodeDataError, "请求参数无效")
			return
		}
	}
	var data any
	var err error
	if c.Param("kind") != "" {
		data, err = service.WorkbookNotes(ctx, id, c.Param("kind"), r, u)
	} else if id == "" && c.Request.Method == "GET" {
		data, err = service.ListBooks(ctx)
	} else {
		data, err = service.Workbooks(ctx, id, r, u)
	}
	if err != nil {
		common.RespondError(c, common.CodeDataError, err.Error())
		return
	}
	common.RespondSuccess(c, data, "success")
}
