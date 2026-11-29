package controller

import (
	"errors"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func SyncAistarsLabConfig(c *gin.Context) {
	var request service.AistarsLabSyncRequest
	if c.Request.Body != nil {
		if err := common.DecodeJson(c.Request.Body, &request); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数无效"})
			return
		}
	}
	result, err := service.SyncAistarsLabConfig(c.Request.Context(), request)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": err.Error()})
		return
	}
	if !request.DryRun {
		if err := syncTaskPluginsOnceContext(c.Request.Context()); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "配置已保存，但插件发布失败，请检查插件运行状态后再试"})
			return
		}
		plugin, ok := jsplugin.DefaultRegistry.Get("aistarslab")
		if !ok || plugin.Meta.Version != result.PluginVersion {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "配置已保存，但预期的 AistarsLab 插件未激活，请检查插件运行状态"})
			return
		}
	}
	recordManageAudit(c, "aistarslab.config.sync", map[string]any{
		"dry_run": request.DryRun, "channel_id": result.ChannelID, "models": result.TotalModels,
	})
	common.ApiSuccess(c, result)
}

func SyncYeepayConfig(c *gin.Context) {
	var request service.YeepaySyncRequest
	if c.Request.Body != nil {
		if err := common.DecodeJson(c.Request.Body, &request); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数无效"})
			return
		}
	}
	result, err := service.SyncYeepayConfig(c.Request.Context(), request)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": err.Error()})
		return
	}
	if !request.DryRun {
		if err := syncTaskPluginsOnceContext(c.Request.Context()); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "配置已保存，但插件发布失败，请检查插件运行状态后再试"})
			return
		}
		plugin, ok := jsplugin.DefaultRegistry.Get("yeepay")
		if !ok || plugin.Meta.Version != result.PluginVersion {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "配置已保存，但预期的 Yeepay 插件未激活，请检查插件运行状态"})
			return
		}
	}
	if !request.DryRun {
		model.RefreshPricing()
	}
	recordManageAudit(c, "yeepay.config.sync", map[string]any{
		"dry_run": request.DryRun, "channel_id": result.ChannelID, "models": result.TotalModels,
	})
	common.ApiSuccess(c, result)
}
