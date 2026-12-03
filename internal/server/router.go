package server

import (
	"context"
	"net/http"
	"strings"
)

type paramsKey struct{}

// Param 取路由路径参数
func Param(r *http.Request, name string) string {
	if p, ok := r.Context().Value(paramsKey{}).(map[string]string); ok {
		return p[name]
	}
	return ""
}

type route struct {
	method string
	segs   []string
	h      http.HandlerFunc
}

// Router 极简路由：支持 /api/books/{id}/chapter 形式的路径参数，零外部依赖
type Router struct {
	routes []route
}

// Handle 注册路由
func (rt *Router) Handle(method, pattern string, h http.HandlerFunc) {
	rt.routes = append(rt.routes, route{method: method, segs: splitPath(pattern), h: h})
}

func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	segs := splitPath(r.URL.Path)
	methodMismatch := false
	for _, rte := range rt.routes {
		params, ok := matchRoute(rte.segs, segs)
		if !ok {
			continue
		}
		if !strings.EqualFold(rte.method, r.Method) {
			methodMismatch = true
			continue
		}
		ctx := context.WithValue(r.Context(), paramsKey{}, params)
		rte.h(w, r.WithContext(ctx))
		return
	}
	if methodMismatch {
		writeError(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	writeError(w, http.StatusNotFound, "接口不存在")
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func matchRoute(pattern, segs []string) (map[string]string, bool) {
	if len(pattern) != len(segs) {
		return nil, false
	}
	var params map[string]string
	for i, p := range pattern {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			if params == nil {
				params = make(map[string]string, 2)
			}
			params[p[1:len(p)-1]] = segs[i]
			continue
		}
		if p != segs[i] {
			return nil, false
		}
	}
	return params, true
}
