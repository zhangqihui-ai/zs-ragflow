//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/permission"
	"ragflow/internal/service/document"
)

func RegisterExtractionRoutes(v1 *gin.RouterGroup) {
	group := v1.Group("/extraction")
	group.Use(func(c *gin.Context) {
		if permission.UserIDFromContext(c.Request.Context()) == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
		c.Next()
	})
	group.GET("/templates", func(c *gin.Context) {
		rows, err := (document.ExtractionStore{DB: dao.DB}).Templates(c.Request.Context())
		extractionResponse(c, rows, err)
	})
	group.POST("/templates", func(c *gin.Context) {
		var req struct {
			Name   string                     `json:"name"`
			Config document.ExtractionRequest `json:"config"`
		}
		if c.ShouldBindJSON(&req) != nil {
			common.RespondError(c, common.CodeParamError, "模板配置无效")
			return
		}
		row, err := (document.ExtractionStore{DB: dao.DB}).SaveTemplate(c.Request.Context(), req.Name, req.Config)
		extractionResponse(c, row, err)
	})
	group.PUT("/templates/:id", func(c *gin.Context) {
		var req struct {
			Name   string                     `json:"name"`
			Config document.ExtractionRequest `json:"config"`
		}
		if c.ShouldBindJSON(&req) != nil {
			common.RespondError(c, common.CodeParamError, "模板配置无效")
			return
		}
		row, err := (document.ExtractionStore{DB: dao.DB}).UpdateTemplate(c.Request.Context(), c.Param("id"), req.Name, req.Config)
		extractionResponse(c, row, err)
	})
	group.DELETE("/templates/:id", func(c *gin.Context) {
		err := (document.ExtractionStore{DB: dao.DB}).DeleteTemplate(c.Request.Context(), c.Param("id"))
		extractionResponse(c, true, err)
	})
	group.POST("/batches", func(c *gin.Context) {
		var req struct {
			KbID   string                     `json:"kb_id"`
			DocIDs []string                   `json:"doc_ids"`
			Config document.ExtractionRequest `json:"config"`
		}
		if c.ShouldBindJSON(&req) != nil {
			common.RespondError(c, common.CodeParamError, "批量抽取配置无效")
			return
		}
		row, err := (document.ExtractionStore{DB: dao.DB}).CreateBatch(c.Request.Context(), req.KbID, req.DocIDs, req.Config)
		extractionResponse(c, row, err)
	})
	group.GET("/batches", func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		rows, err := (document.ExtractionStore{DB: dao.DB}).History(c.Request.Context(), c.Query("kb_id"), max(1, page))
		extractionResponse(c, rows, err)
	})
	group.POST("/batches/:id/cancel", func(c *gin.Context) {
		err := (document.ExtractionStore{DB: dao.DB}).CancelPending(c.Request.Context(), c.Param("id"))
		extractionResponse(c, true, err)
	})
	group.GET("/batches/:id", func(c *gin.Context) {
		row, err := (document.ExtractionStore{DB: dao.DB}).Batch(c.Request.Context(), c.Param("id"))
		extractionResponse(c, row, err)
	})
}
func extractionResponse(c *gin.Context, value any, err error) {
	if err != nil {
		common.RespondError(c, common.CodeDataError, err.Error())
		return
	}
	common.RespondSuccess(c, value, "success")
}
