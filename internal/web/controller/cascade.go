package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/cascade"
)

type CascadeController struct {
	engine *cascade.Engine
	access cascade.SshAccessService
}

func NewCascadeController(g *gin.RouterGroup) *CascadeController {
	xrayService := service.XrayService{}
	a := &CascadeController{engine: cascade.NewEngine(xrayService.SetToNeedRestart)}
	g = g.Group("/cascade")
	g.GET("/overview", a.overview)
	g.GET("/job", a.job)
	g.POST("/planAdd", a.planAdd)
	g.POST("/add", a.add)
	g.POST("/planRemove", a.planRemove)
	g.POST("/remove", a.remove)
	g.POST("/fix", a.fix)
	g.GET("/editForm/:id", a.editForm)
	g.POST("/planEdit", a.planEdit)
	g.POST("/edit", a.edit)
	g.GET("/ssh/list", a.sshList)
	g.POST("/ssh/add", a.sshAdd)
	g.POST("/ssh/update/:id", a.sshUpdate)
	g.POST("/ssh/del/:id", a.sshDel)
	g.POST("/ssh/check/:id", a.sshCheck)
	g.POST("/ssh/forgetHosts/:id", a.sshForgetHosts)
	return a
}

func (a *CascadeController) reply(c *gin.Context, obj any, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, obj, nil)
}

func bindCascade[T any](a *CascadeController, c *gin.Context, run func(T) (any, error)) {
	var req T
	if err := c.ShouldBind(&req); err != nil {
		a.reply(c, nil, err)
		return
	}
	obj, err := run(req)
	a.reply(c, obj, err)
}

func (a *CascadeController) overview(c *gin.Context) {
	overview, err := a.engine.Overview()
	a.reply(c, overview, err)
}

func (a *CascadeController) job(c *gin.Context) {
	jsonObj(c, cascade.Jobs.Current(), nil)
}

func (a *CascadeController) planAdd(c *gin.Context) {
	bindCascade(a, c, func(req cascade.AddRequest) (any, error) { return a.engine.PlanAdd(req) })
}

func (a *CascadeController) add(c *gin.Context) {
	bindCascade(a, c, func(req cascade.AddRequest) (any, error) { return a.engine.Add(req) })
}

func (a *CascadeController) planRemove(c *gin.Context) {
	bindCascade(a, c, func(req cascade.RemoveRequest) (any, error) { return a.engine.PlanRemove(req) })
}

func (a *CascadeController) remove(c *gin.Context) {
	bindCascade(a, c, func(req cascade.RemoveRequest) (any, error) { return a.engine.Remove(req) })
}

func (a *CascadeController) fix(c *gin.Context) {
	overview, err := a.engine.Fix()
	a.reply(c, overview, err)
}

func (a *CascadeController) editForm(c *gin.Context) {
	a.withID(c, func(id int) (any, error) { return a.engine.EditForm(id) })
}

func (a *CascadeController) planEdit(c *gin.Context) {
	bindCascade(a, c, func(req cascade.EditRequest) (any, error) { return a.engine.PlanEdit(req) })
}

func (a *CascadeController) edit(c *gin.Context) {
	bindCascade(a, c, func(req cascade.EditRequest) (any, error) { return a.engine.Edit(req) })
}

func (a *CascadeController) sshList(c *gin.Context) {
	rows, err := a.access.List()
	a.reply(c, rows, err)
}

func (a *CascadeController) sshAdd(c *gin.Context) {
	bindCascade(a, c, func(req cascade.SshAccessInput) (any, error) { return a.access.Create(&req) })
}

func (a *CascadeController) withID(c *gin.Context, run func(id int) (any, error)) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		a.reply(c, nil, err)
		return
	}
	obj, err := run(id)
	a.reply(c, obj, err)
}

func (a *CascadeController) sshUpdate(c *gin.Context) {
	a.withID(c, func(id int) (any, error) {
		var req cascade.SshAccessInput
		if err := c.ShouldBind(&req); err != nil {
			return nil, err
		}
		return a.access.Update(id, &req)
	})
}

func (a *CascadeController) sshDel(c *gin.Context) {
	a.withID(c, func(id int) (any, error) { return nil, a.access.Delete(id) })
}

func (a *CascadeController) sshForgetHosts(c *gin.Context) {
	a.withID(c, func(id int) (any, error) { return nil, a.access.ForgetHosts(id) })
}

func (a *CascadeController) sshCheck(c *gin.Context) {
	a.withID(c, func(id int) (any, error) {
		var req struct {
			Address string `json:"address" form:"address"`
		}
		if err := c.ShouldBind(&req); err != nil {
			return nil, err
		}
		return cascade.CheckSshAccess(c.Request.Context(), id, req.Address)
	})
}
