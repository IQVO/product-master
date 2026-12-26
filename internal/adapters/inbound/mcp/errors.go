package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/claudioed/product-master/internal/application/errdesc"
	"github.com/claudioed/product-master/internal/application/repository"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// errorCatalogue names each typed error a read tool can meet with the same
// stable slug the REST adapter uses as the last segment of its RFC 7807
// "type" URI (internal/adapters/inbound/http/errors.go), in the same match
// order, so a client sees one error vocabulary over both surfaces.
var errorCatalogue = []struct {
	target error
	slug   string
}{
	{usecases.ErrInvalidListQuery, "malformed-request"},
	{product.ErrInvalidSKU, "invalid-sku"},
	{product.ErrInvalidPackLevel, "invalid-pack-level"},
	{product.ErrVariableMeasureUnsupported, "variable-measure-unsupported"},
	{product.ErrInvalidGTIN, "invalid-gtin"},
	{product.ErrInvalidPackQuantity, "invalid-pack-quantity"},
	{product.ErrInvalidReason, "invalid-reason"},
	{product.ErrInvalidDimension, "invalid-dimension"},
	{product.ErrInvalidWeight, "invalid-weight"},
	{repository.ErrProductNotFound, "product-not-found"},
	{repository.ErrGtinNotFound, "gtin-not-found"},
	{product.ErrPackLevelNotFound, "pack-level-not-found"},
	{product.ErrNotClassified, "product-classification-not-found"},
	{product.ErrGtinAlreadyAssigned, "gtin-already-assigned"},
	{product.ErrPackQuantityImmutable, "pack-quantity-immutable"},
	{product.ErrPackLevelOrder, "pack-level-order"},
	{product.ErrPackDimensionsBelowContents, "pack-dimensions-below-contents"},
	{product.ErrPackLevelInUse, "pack-level-in-use"},
	{repository.ErrConcurrentModification, "concurrent-modification"},
}

// slugFor returns the REST slug of err; ok is false for an untyped error.
func slugFor(err error) (slug string, ok bool) {
	for _, entry := range errorCatalogue {
		if errors.Is(err, entry.target) {
			return entry.slug, true
		}
	}
	return "", false
}

// toolError builds a tool-level error "<slug>: <detail>". Returned from a
// handler it becomes an isError tool result, never a transport failure.
func toolError(slug, detail string) error {
	return fmt.Errorf("%s: %s", slug, detail)
}

// mapError turns a use-case/repository error into the tool error the model
// sees. Typed errors are prefixed with their REST slug and keep their
// message; anything else is logged and reported generically so
// infrastructure details (DSNs, SQL) never reach the model.
func mapError(ctx context.Context, err error) error {
	if slug, ok := slugFor(err); ok {
		return toolError(slug, err.Error())
	}
	slog.ErrorContext(ctx, "mcp tool failed with an unexpected error", "error", logReplacer.Replace(errdesc.Safe(err)))
	return toolError("internal-error", "an unexpected internal error occurred")
}
