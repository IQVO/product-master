package product

import (
	"errors"
	"fmt"
	"time"
)

// Shelf life of a product (ADR 0020). This context owns the rule only: the
// dates of the goods, and refusing or skipping short-dated stock, belong to
// the consumers.

// MaxShelfLifeDays bounds every number of days of the rule.
const MaxShelfLifeDays = 36500

var (
	// ErrInvalidShelfLife is returned for a rule that breaks an invariant of
	// NewShelfLife.
	ErrInvalidShelfLife = errors.New("invalid shelf life")
	// ErrShelfLifeNotDeclared is returned when a product never declared a
	// shelf life. A declared NONE is not this case.
	ErrShelfLifeNotDeclared = errors.New("no shelf life is declared for this product")
)

// DateBasis is what the date printed on the goods means.
type DateBasis string

// The closed set of date bases.
const (
	// DateBasisExpiry is a date after which the goods must not be used.
	DateBasisExpiry DateBasis = "EXPIRY"
	// DateBasisBestBefore is a date after which the goods lose quality.
	DateBasisBestBefore DateBasis = "BEST_BEFORE"
	// DateBasisNone declares that the product is not date-controlled.
	DateBasisNone DateBasis = "NONE"
)

// ShelfLife is the immutable value object of one rule. Two rules are equal
// (==) when every field is. totalDays 0 means "not given": a given total is
// at least 1.
type ShelfLife struct {
	dateBasis        DateBasis
	totalDays        int
	minDaysAtReceipt int
	minDaysAtShip    int
}

// NewShelfLife validates a rule: minDaysAtShip <= minDaysAtReceipt <=
// totalDays (nil when not given), and NONE carries no days at all.
func NewShelfLife(dateBasis string, totalDays *int, minDaysAtReceipt, minDaysAtShip int) (ShelfLife, error) {
	refuse := func(rule string) (ShelfLife, error) {
		return ShelfLife{}, fmt.Errorf("%w: %s", ErrInvalidShelfLife, rule)
	}
	basis := DateBasis(dateBasis)
	switch basis {
	case DateBasisExpiry, DateBasisBestBefore:
	case DateBasisNone:
		if totalDays != nil || minDaysAtReceipt != 0 || minDaysAtShip != 0 {
			return refuse("dateBasis NONE takes no totalShelfLifeDays and both minimums 0")
		}
	default:
		return refuse("dateBasis must be EXPIRY, BEST_BEFORE or NONE")
	}
	if outsideDays(minDaysAtReceipt, 0) || outsideDays(minDaysAtShip, 0) {
		return refuse(fmt.Sprintf("minDaysAtReceipt and minDaysAtShip must be 0..%d", MaxShelfLifeDays))
	}
	if minDaysAtShip > minDaysAtReceipt {
		return refuse("minDaysAtShip must not exceed minDaysAtReceipt")
	}
	if totalDays == nil {
		return RehydrateShelfLife(basis, nil, minDaysAtReceipt, minDaysAtShip), nil
	}
	if outsideDays(*totalDays, 1) {
		return refuse(fmt.Sprintf("totalShelfLifeDays must be 1..%d", MaxShelfLifeDays))
	}
	if minDaysAtReceipt > *totalDays {
		return refuse("minDaysAtReceipt must not exceed totalShelfLifeDays")
	}
	return RehydrateShelfLife(basis, totalDays, minDaysAtReceipt, minDaysAtShip), nil
}

func outsideDays(n, least int) bool { return n < least || n > MaxShelfLifeDays }

// RehydrateShelfLife rebuilds a persisted rule without validation.
func RehydrateShelfLife(dateBasis DateBasis, totalDays *int, minDaysAtReceipt, minDaysAtShip int) ShelfLife {
	s := ShelfLife{dateBasis: dateBasis, minDaysAtReceipt: minDaysAtReceipt, minDaysAtShip: minDaysAtShip}
	if totalDays != nil {
		s.totalDays = *totalDays
	}
	return s
}

// DateBasis returns what the date on the goods means.
func (s ShelfLife) DateBasis() DateBasis { return s.dateBasis }

// TotalDays returns the days from production to the date, when given.
func (s ShelfLife) TotalDays() (int, bool) { return s.totalDays, s.totalDays != 0 }

// MinDaysAtReceipt returns the days that must remain when goods arrive.
func (s ShelfLife) MinDaysAtReceipt() int { return s.minDaysAtReceipt }

// MinDaysAtShip returns the days that must remain when goods leave.
func (s ShelfLife) MinDaysAtShip() int { return s.minDaysAtShip }

// ShelfLife returns the declared rule, or ErrShelfLifeNotDeclared.
func (p *Product) ShelfLife() (ShelfLife, error) {
	if p.shelfLife == nil {
		return ShelfLife{}, ErrShelfLifeNotDeclared
	}
	return *p.shelfLife, nil
}

// WithShelfLife returns a copy of p carrying s, with no event and no version
// change (used to rehydrate a persisted product).
func (p *Product) WithShelfLife(s ShelfLife) *Product {
	out := *p
	out.shelfLife = &s
	return &out
}

// DeclareShelfLife sets or replaces the rule. The identical rule is no
// change; the first NONE is one, because "not date-controlled" is a
// declaration and "never declared" is not.
func (p *Product) DeclareShelfLife(s ShelfLife, now time.Time) []Event {
	if p.shelfLife != nil && *p.shelfLife == s {
		return nil
	}
	p.shelfLife = &s
	p.bump()
	return []Event{ProductShelfLifeDeclared{Header: p.header(now), ShelfLife: s}}
}
