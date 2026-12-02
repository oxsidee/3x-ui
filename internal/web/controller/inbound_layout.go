package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

func (a *InboundController) getInboundLayout(c *gin.Context) {
	layout, err := database.GetInboundLayout(session.GetLoginUser(c).Id)
	jsonObj(c, layout, err)
}

func (a *InboundController) saveInboundLayout(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	input, ok := middleware.BindJSONAndValidate[model.InboundLayout](c)
	if !ok {
		return
	}
	layout, err := database.SaveInboundLayout(session.GetLoginUser(c).Id, input.Revision, input.Groups)
	if errors.Is(err, database.ErrInboundLayoutConflict) {
		err = errors.New(I18nWeb(c, "pages.inbounds.layout.conflict"))
	}
	if errors.Is(err, database.ErrInboundLayoutInvalid) {
		err = errors.New(I18nWeb(c, "pages.inbounds.layout.invalid"))
	}
	jsonObj(c, layout, err)
}
