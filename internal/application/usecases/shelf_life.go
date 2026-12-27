package usecases

import (
	"context"
	"time"

	"github.com/claudioed/product-master/internal/domain/product"
)

// DeclareShelfLifeCommand is the input of DeclareShelfLife. TotalDays is nil
// when not given.
type DeclareShelfLifeCommand struct {
	SKU              string
	DateBasis        string
	TotalDays        *int
	MinDaysAtReceipt int
	MinDaysAtShip    int
}

// DeclareShelfLifeResult is the product after the call, its rule and whether
// it had none before (201) rather than an existing one repeated or replaced
// (200).
type DeclareShelfLifeResult struct {
	Product   *product.Product
	ShelfLife product.ShelfLife
	Created   bool
}

// DeclareShelfLife declares the shelf-life rule of a registered product
// (ADR 0020).
type DeclareShelfLife struct {
	Writer
}

// Handle runs the use case.
func (uc *DeclareShelfLife) Handle(ctx context.Context, cmd DeclareShelfLifeCommand) (DeclareShelfLifeResult, error) {
	sku, err := parseSKU(cmd.SKU)
	if err != nil {
		return DeclareShelfLifeResult{}, err
	}
	rule, err := product.NewShelfLife(cmd.DateBasis, cmd.TotalDays, cmd.MinDaysAtReceipt, cmd.MinDaysAtShip)
	if err != nil {
		return DeclareShelfLifeResult{}, err
	}
	res := DeclareShelfLifeResult{ShelfLife: rule}
	res.Product, err = uc.change(ctx, sku, func(p *product.Product, now time.Time) ([]product.Event, error) {
		_, undeclared := p.ShelfLife()
		res.Created = undeclared != nil
		return p.DeclareShelfLife(rule, now), nil
	})
	if err != nil {
		return DeclareShelfLifeResult{}, err
	}
	return res, nil
}
