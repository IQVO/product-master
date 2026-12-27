package http_test

import (
	"net/http"
	"testing"

	"github.com/claudioed/product-master/internal/application/repository"
)

const shelfLifePath = "/products/SKU-1/shelf-life"

func TestDeclareShelfLife_Statuses(t *testing.T) {
	f := newFixture(t)
	body := `{"dateBasis":"BEST_BEFORE","totalShelfLifeDays":365,"minDaysAtReceipt":180,"minDaysAtShip":30}`
	expectProblem(t, f.do(t, http.MethodPut, shelfLifePath, body), http.StatusNotFound, "product-not-found")
	f.mustDo(t, http.MethodPut, "/products/SKU-1", `{}`, http.StatusCreated)

	want := `{"sku":"SKU-1","dateBasis":"BEST_BEFORE","totalShelfLifeDays":365,"minDaysAtReceipt":180,"minDaysAtShip":30,"version":2}` + "\n"
	for _, status := range []int{http.StatusCreated, http.StatusOK} {
		if r := f.mustDo(t, http.MethodPut, shelfLifePath, body, status); r.raw != want {
			t.Fatalf("body = %s, want %s", r.raw, want)
		}
	}
	// The PUT replaces the whole rule: an omitted field returns to its default.
	want = `{"sku":"SKU-1","dateBasis":"NONE","minDaysAtReceipt":0,"minDaysAtShip":0,"version":3}` + "\n"
	if r := f.mustDo(t, http.MethodPut, shelfLifePath, `{"dateBasis":"NONE"}`, http.StatusOK); r.raw != want {
		t.Fatalf("body = %s, want %s", r.raw, want)
	}
	if r := f.mustDo(t, http.MethodGet, shelfLifePath, "", http.StatusOK); r.raw != want {
		t.Fatalf("GET body = %s, want %s", r.raw, want)
	}

	f.repo.saveErr = repository.ErrConcurrentModification
	expectProblem(t, f.do(t, http.MethodPut, shelfLifePath, body), http.StatusConflict, "concurrent-modification")
	f.repo.saveErr = errDB
	expectProblem(t, f.do(t, http.MethodPut, shelfLifePath, body), http.StatusInternalServerError, "internal-error")
}

func TestDeclareShelfLife_Refusals(t *testing.T) {
	f := newFixture(t)
	f.mustDo(t, http.MethodPut, "/products/SKU-1", `{}`, http.StatusCreated)
	for body, slug := range map[string]string{
		`{}`:                   "invalid-shelf-life",
		`{"dateBasis":null}`:   "invalid-shelf-life",
		`{"dateBasis":"none"}`: "invalid-shelf-life",
		`{"dateBasis":"EXPIRY","totalShelfLifeDays":0}`:                      "invalid-shelf-life",
		`{"dateBasis":"EXPIRY","minDaysAtShip":1}`:                           "invalid-shelf-life",
		`{"dateBasis":"EXPIRY","totalShelfLifeDays":5,"minDaysAtReceipt":6}`: "invalid-shelf-life",
		`{"dateBasis":"NONE","minDaysAtReceipt":1}`:                          "invalid-shelf-life",
		`{"dateBasis":"EXPIRY","totalShelfLifeDays":null}`:                   "malformed-request",
		`{"dateBasis":"EXPIRY","minDaysAtReceipt":null}`:                     "malformed-request",
		`{"dateBasis":"EXPIRY","minDaysAtShip":null}`:                        "malformed-request",
		`{"dateBasis":"EXPIRY","minDaysAtShip":"3"}`:                         "malformed-request",
		`{"dateBasis":"EXPIRY","minDaysAtShip":1.5}`:                         "malformed-request",
		`{"dateBasis":"EXPIRY","lot":"A"}`:                                   "malformed-request",
	} {
		t.Run(body, func(t *testing.T) {
			expectProblem(t, f.do(t, http.MethodPut, shelfLifePath, body), http.StatusBadRequest, slug)
		})
	}
	expectProblem(t, f.do(t, http.MethodPut, "/products/bad%20sku/shelf-life", `{"dateBasis":"NONE"}`), http.StatusBadRequest, "invalid-sku")
	expectProblem(t, f.do(t, http.MethodGet, shelfLifePath, ""), http.StatusNotFound, "shelf-life-not-declared")
}

func TestGetShelfLife_Statuses(t *testing.T) {
	f := newFixture(t)
	expectProblem(t, f.do(t, http.MethodGet, shelfLifePath, ""), http.StatusNotFound, "product-not-found")
	expectProblem(t, f.do(t, http.MethodGet, "/products/bad%20sku/shelf-life", ""), http.StatusBadRequest, "invalid-sku")
	f.mustDo(t, http.MethodPut, "/products/SKU-1", `{}`, http.StatusCreated)
	expectProblem(t, f.do(t, http.MethodGet, shelfLifePath, ""), http.StatusNotFound, "shelf-life-not-declared")
	f.repo.getErr = errDB
	expectProblem(t, f.do(t, http.MethodGet, shelfLifePath, ""), http.StatusInternalServerError, "internal-error")
}
