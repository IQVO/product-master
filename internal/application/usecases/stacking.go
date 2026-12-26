package usecases

import (
	"context"
	"time"

	"github.com/claudioed/product-master/internal/domain/product"
)

// DeclareStackingCommand is the input of DeclareStacking.
type DeclareStackingCommand struct {
	SKU           string
	Level         string
	Orientation   string
	MaxLoadOnTopG int64
}

// DeclareStackingResult is the product after the call, the declaration and
// whether the level had none before (201) rather than an existing one
// repeated or replaced (200).
type DeclareStackingResult struct {
	Product  *product.Product
	Level    product.PackLevel
	Stacking product.Stacking
	Created  bool
}

// DeclareStacking declares the stackability and orientation of an active
// INNER or CASE pack level (ADR 0019).
type DeclareStacking struct {
	Writer
}

// Handle runs the use case.
func (uc *DeclareStacking) Handle(ctx context.Context, cmd DeclareStackingCommand) (DeclareStackingResult, error) {
	sku, err := parseSKU(cmd.SKU)
	if err != nil {
		return DeclareStackingResult{}, err
	}
	level, err := product.ParsePackLevel(cmd.Level)
	if err != nil {
		return DeclareStackingResult{}, err
	}
	stacking, err := product.NewStacking(cmd.Orientation, cmd.MaxLoadOnTopG)
	if err != nil {
		return DeclareStackingResult{}, err
	}
	res := DeclareStackingResult{Level: level, Stacking: stacking}
	res.Product, err = uc.change(ctx, sku, func(p *product.Product, now time.Time) ([]product.Event, error) {
		def, _ := p.PackLevels().Active(level)
		_, had := def.Stacking()
		res.Created = !had
		return p.DeclareStacking(level, stacking, now)
	})
	if err != nil {
		return DeclareStackingResult{}, err
	}
	return res, nil
}
