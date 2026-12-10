package app_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"

	"go-rent/api/docs"
	"go-rent/api/internal/platform"
)

var (
	specOnce   sync.Once
	specDoc    *openapi3.T
	specRouter routers.Router
	specErr    error
)

func loadSpec() (*openapi3.T, routers.Router, error) {
	specOnce.Do(func() {
		loader := openapi3.NewLoader()
		specDoc, specErr = loader.LoadFromData(docs.Spec)
		if specErr != nil {
			return
		}
		if specErr = specDoc.Validate(context.Background()); specErr != nil {
			return
		}
		specRouter, specErr = gorillamux.NewRouter(specDoc)
	})
	return specDoc, specRouter, specErr
}

func contractCheck(t *testing.T, request *http.Request, recorder *httptest.ResponseRecorder) {
	t.Helper()
	_, router, err := loadSpec()
	if err != nil {
		t.Errorf("the OpenAPI spec cannot be loaded: %v", err)
		return
	}
	route, pathParams, err := router.FindRoute(request)
	if err != nil {
		return
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: request, PathParams: pathParams, Route: route},
		Status:                 recorder.Code,
		Header:                 recorder.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	input.SetBodyBytes(recorder.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), input); err != nil {
		t.Errorf("the response of %s %s (status %d) does not match the OpenAPI spec: %v\nbody: %s",
			request.Method, request.URL.Path, recorder.Code, err, truncateForLog(recorder.Body.String()))
	}
}

func truncateForLog(text string) string {
	if len(text) > 400 {
		return text[:400] + "..."
	}
	return text
}

func TestOpenAPISpecIsValid(t *testing.T) {
	doc, _, err := loadSpec()
	if err != nil {
		t.Fatalf("invalid spec: %v", err)
	}
	if doc.OpenAPI != "3.0.3" || doc.Info.Title == "" || doc.Info.Version == "" {
		t.Fatal("info and version must be filled in")
	}
	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.Summary == "" || len(operation.Tags) == 0 {
				t.Errorf("%s %s needs a summary and a tag", method, path)
			}
			if operation.Responses.Status(200) == nil && operation.Responses.Status(201) == nil && operation.Responses.Status(204) == nil && operation.Responses.Status(202) == nil {
				t.Errorf("%s %s documents no success response", method, path)
			}
		}
	}
}

func ginToOpenAPIPath(path string) string {
	return regexp.MustCompile(`:([A-Za-z_]+)`).ReplaceAllString(strings.TrimPrefix(path, apiPrefix), "{$1}")
}

func TestOpenAPIMatchesTheRegisteredRoutes(t *testing.T) {
	doc, _, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	engine := testRouter.(*gin.Engine)

	registered := map[string]bool{}
	for _, route := range engine.Routes() {
		if strings.HasPrefix(route.Path, apiPrefix+"/") {
			registered[route.Method+" "+ginToOpenAPIPath(route.Path)] = true
		}
	}
	documented := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented[method+" "+path] = true
		}
	}

	var undocumented, ghosts []string
	for key := range registered {
		if !documented[key] {
			undocumented = append(undocumented, key)
		}
	}
	for key := range documented {
		if !registered[key] {
			ghosts = append(ghosts, key)
		}
	}
	sort.Strings(undocumented)
	sort.Strings(ghosts)
	if len(undocumented) > 0 {
		t.Errorf("routes missing from the spec:\n  %s", strings.Join(undocumented, "\n  "))
	}
	if len(ghosts) > 0 {
		t.Errorf("operations in the spec that the router does not serve:\n  %s", strings.Join(ghosts, "\n  "))
	}
	if len(registered) != 111 {
		t.Errorf("expected 111 API routes, found %d; update this guard when the API changes on purpose", len(registered))
	}
}

func TestOpenAPIPermissionsMatchTheMiddleware(t *testing.T) {
	reset(t)
	doc, _, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	for _, role := range []string{"customer", "admin", "management", "superadmin"} {
		_, tokens[role] = newUser(t, role+"@example.com", role)
	}
	concrete := func(path string) string {
		return regexp.MustCompile(`\{[a-z_]+\}`).ReplaceAllStringFunc(path, func(param string) string {
			if param == "{slug}" {
				return "some-car"
			}
			return "1"
		})
	}
	blocked := func(status int) bool { return status == 401 || status == 403 }

	paths := make([]string, 0)
	for path := range doc.Paths.Map() {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		for method, operation := range doc.Paths.Map()[path].Operations() {
			name := method + " " + path
			target := concrete(path)
			var body any
			if method == "POST" || method == "PATCH" {
				body = map[string]any{}
			}
			permission, hasPermission := operation.Extensions["x-permission"].(string)
			protected := operation.Security != nil && len(*operation.Security) > 0

			t.Run(name, func(t *testing.T) {
				if !protected {
					if status := call(t, method, target, "", body).status; status == 401 {
						t.Fatalf("a public operation must not demand a token, got %d", status)
					}
					return
				}
				if status := call(t, method, target, "", body).status; status != 401 {
					t.Fatalf("without a token want 401, got %d", status)
				}
				for role, token := range tokens {
					status := call(t, method, target, token, body).status
					switch {
					case !hasPermission && blocked(status):
						t.Errorf("%s may use an operation that only needs a login, got %d", role, status)
					case hasPermission && holdsAny(role, permission) && blocked(status):
						t.Errorf("%s has %s but got %d", role, permission, status)
					case hasPermission && !holdsAny(role, permission) && status != 403:
						t.Errorf("%s lacks %s and must get 403, got %d", role, permission, status)
					}
				}
			})
			if hasPermission {
				known := false
				for _, role := range []string{"customer", "admin", "management", "superadmin"} {
					known = known || holdsAny(role, permission)
				}
				if !known {
					t.Errorf("%s names the permission %q which no role has", name, permission)
				}
			}
		}
	}
}

func TestOpenAPIServedAtTheRoot(t *testing.T) {
	request := httptest.NewRequest("GET", "/openapi.yaml", nil)
	recorder := httptest.NewRecorder()
	testRouter.ServeHTTP(recorder, request)
	eq(t, recorder.Code, 200, "status")
	if !strings.Contains(recorder.Header().Get("Content-Type"), "yaml") {
		t.Fatalf("Content-Type = %q", recorder.Header().Get("Content-Type"))
	}
	if !bytes.Equal(recorder.Body.Bytes(), docs.Spec) {
		t.Fatal("the served document must be the embedded spec")
	}
	if !strings.HasPrefix(recorder.Body.String(), "openapi: 3.0.3") {
		t.Fatalf("unexpected content: %.60s", recorder.Body.String())
	}
	_ = fmt.Sprint()
}

func TestAPIReferencePageIsServed(t *testing.T) {
	request := httptest.NewRequest("GET", "/docs", nil)
	recorder := httptest.NewRecorder()
	testRouter.ServeHTTP(recorder, request)
	eq(t, recorder.Code, 200, "status")
	if !strings.HasPrefix(recorder.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("Content-Type = %q", recorder.Header().Get("Content-Type"))
	}
	page := recorder.Body.String()
	for _, want := range []string{`id="api-reference"`, `data-url="/openapi.yaml"`, "Rent-car API reference"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page must contain %q", want)
		}
	}
	if !bytes.Equal(recorder.Body.Bytes(), docs.Page) {
		t.Fatal("the served page must be the embedded page")
	}
}

func holdsAny(role, permissions string) bool {
	for _, permission := range strings.Split(permissions, "|") {
		if platform.HasPermission(role, permission) {
			return true
		}
	}
	return false
}

func TestSweepHoldsRoute(t *testing.T) {
	reset(t)
	t.Setenv("CRON_SECRET", "sweep-secret")

	unauth := httptest.NewRequest("GET", "/internal/sweep-holds", nil)
	unauthRec := httptest.NewRecorder()
	testRouter.ServeHTTP(unauthRec, unauth)
	eq(t, unauthRec.Code, 401, "missing cron secret")

	okReq := httptest.NewRequest("GET", "/internal/sweep-holds", nil)
	okReq.Header.Set("Authorization", "Bearer sweep-secret")
	okRec := httptest.NewRecorder()
	testRouter.ServeHTTP(okRec, okReq)
	eq(t, okRec.Code, 200, "authorized sweep")
}
