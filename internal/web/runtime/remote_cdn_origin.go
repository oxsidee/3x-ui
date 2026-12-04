package runtime

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/mhsanaei/3x-ui/v3/internal/web/cdnorigin"
)

func (r *Remote) CdnOrigin(ctx context.Context, config *cdnorigin.CdnOriginConfig) (cdnorigin.CdnOriginView, error) {
	method := http.MethodGet
	var body any
	if config != nil {
		method = http.MethodPost
		body = config
	}
	result, err := r.do(ctx, method, "panel/api/cdn-origin", body)
	var view cdnorigin.CdnOriginView
	if err != nil {
		return view, err
	}
	err = json.Unmarshal(result.Obj, &view)
	return view, err
}
