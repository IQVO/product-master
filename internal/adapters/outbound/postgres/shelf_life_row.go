package postgres

import "github.com/claudioed/product-master/internal/domain/product"

// shelfLifeRow is the persisted shelf-life rule (ADR 0020). A nil dateBasis
// means the product never declared one; a declared NONE has a value.
type shelfLifeRow struct {
	dateBasis        *string
	totalDays        *int
	minDaysAtReceipt *int
	minDaysAtShip    *int
}

func shelfLifeRowOf(p *product.Product) shelfLifeRow {
	rule, err := p.ShelfLife()
	if err != nil {
		return shelfLifeRow{}
	}
	basis, atReceipt, atShip := string(rule.DateBasis()), rule.MinDaysAtReceipt(), rule.MinDaysAtShip()
	row := shelfLifeRow{dateBasis: &basis, minDaysAtReceipt: &atReceipt, minDaysAtShip: &atShip}
	if total, given := rule.TotalDays(); given {
		row.totalDays = &total
	}
	return row
}

// restore returns p carrying the stored rule, if there is one.
func (r shelfLifeRow) restore(p *product.Product) *product.Product {
	if r.dateBasis == nil || r.minDaysAtReceipt == nil || r.minDaysAtShip == nil {
		return p
	}
	return p.WithShelfLife(product.RehydrateShelfLife(product.DateBasis(*r.dateBasis), r.totalDays, *r.minDaysAtReceipt, *r.minDaysAtShip))
}
