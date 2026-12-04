package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/web/cdnorigin"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type cdnOriginController struct {
	manager *cdnorigin.Manager
	nodes   service.NodeService
}

func newCdnOriginController(api *gin.RouterGroup, manager *cdnorigin.Manager) {
	controller := &cdnOriginController{manager: manager}
	group := api.Group("/cdn-origin")
	group.GET("", controller.local)
	group.POST("", controller.local)
	group.GET("/nodes/:id", controller.remote)
	group.POST("/nodes/:id", controller.remote)
}

func readCdnOriginConfig(c *gin.Context) (*cdnorigin.CdnOriginConfig, error) {
	if c.Request.Method != http.MethodPost {
		return nil, nil
	}
	var config cdnorigin.CdnOriginConfig
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if err := c.ShouldBindJSON(&config); err != nil {
		return nil, err
	}
	if config.Rules == nil {
		return nil, errors.New("the CDN origin rules array is required")
	}
	return &config, nil
}

func (a *cdnOriginController) local(c *gin.Context) {
	config, err := readCdnOriginConfig(c)
	if err == nil && config != nil {
		err = a.manager.Save(c.Request.Context(), *config)
	}
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	view, err := a.manager.View(c.Request.Context())
	jsonObj(c, view, err)
}

func (a *cdnOriginController) remote(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 1 {
		jsonObj(c, nil, errors.New("invalid node ID"))
		return
	}
	config, err := readCdnOriginConfig(c)
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	node, err := a.nodes.GetById(id)
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	manager := runtime.GetManager()
	if !node.Enable || manager == nil {
		jsonObj(c, nil, errors.New("the node is unavailable"))
		return
	}
	remote, err := manager.RemoteFor(node)
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	view, err := remote.CdnOrigin(c.Request.Context(), config)
	jsonObj(c, view, err)
}
