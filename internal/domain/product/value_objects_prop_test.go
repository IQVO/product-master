package product

import (
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// Stateless properties of the Product package's value objects (fleet standard class B, Hughes's
// kinds): Classification is a set (metamorphic: order-independent; algebraic: Equal is an
// equivalence; round trip through its getters), Discrepancy against an exact rational oracle, and
// PackLevel.Below a strict total order on the four levels.

var pmAllTags = []HandlingTag{Hazmat, Fragile, TemperatureSensitive, Oversized, HighValue}

// pmDrawClassification draws a valid classification from its parts (tags in a random order).
func pmDrawClassification(t *rapid.T, label string) ([]HandlingTag, TemperatureClass, DOTHazardClass) {
	tags := rapid.Permutation(pmAllTags).Draw(t, label+"Order")[:rapid.IntRange(1, len(pmAllTags)).Draw(t, label+"Count")]
	temp := NoTemperatureClass
	if slices.Contains(tags, TemperatureSensitive) {
		temp = rapid.SampledFrom([]TemperatureClass{Ambient, Chilled, Frozen}).Draw(t, label+"Temp")
	}
	dot := NoDOTHazardClass
	if slices.Contains(tags, Hazmat) {
		dot = DOTHazardClass(rapid.IntRange(0, 9).Draw(t, label+"DOT"))
	}
	return tags, temp, dot
}

// TestClassificationIsASetProp: the order of the tags never matters, Tags() is the stable
// declaration order, Equal is reflexive and symmetric and agrees with "same tags, same classes",
// and a classification rebuilt from its getters (the repository path) equals it.
func TestClassificationIsASetProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		tags, temp, dot := pmDrawClassification(t, "a")
		a, err := NewClassification(tags, temp, dot)
		if err != nil {
			t.Fatalf("valid classification refused: %v", err)
		}
		shuffled, err := NewClassification(rapid.Permutation(tags).Draw(t, "shuffled"), temp, dot)
		if err != nil || !a.Equal(shuffled) || !shuffled.Equal(a) || !slices.Equal(a.Tags(), shuffled.Tags()) {
			t.Fatalf("order changed the classification: %v vs %v (%v)", a.Tags(), shuffled.Tags(), err)
		}
		pmCheckClassGetters(t, a, tags, temp, dot)
		if r := RehydrateClassification(a.Tags(), a.TemperatureClass(), a.DOTHazardClass()); !r.Equal(a) || !a.Equal(r) {
			t.Fatalf("rehydrated %v differs from %v", r.Tags(), a.Tags())
		}
		btags, btemp, bdot := pmDrawClassification(t, "b")
		b, _ := NewClassification(btags, btemp, bdot)
		same := slices.Equal(a.Tags(), b.Tags()) && temp == btemp && dot == bdot
		if a.Equal(b) != same || b.Equal(a) != same {
			t.Fatalf("Equal(%v %s %d, %v %s %d) = %v, want %v", a.Tags(), temp, dot, b.Tags(), btemp, bdot, a.Equal(b), same)
		}
	})
}

// pmCheckClassGetters: HasTag is membership, Tags() is the stable declaration order, and the two
// classes read back as given.
func pmCheckClassGetters(t *rapid.T, a Classification, tags []HandlingTag, temp TemperatureClass, dot DOTHazardClass) {
	var want []HandlingTag
	for _, tag := range pmAllTags {
		if slices.Contains(tags, tag) {
			want = append(want, tag)
		}
		if a.HasTag(tag) != slices.Contains(tags, tag) {
			t.Fatalf("HasTag(%s) = %v for %v", tag, a.HasTag(tag), tags)
		}
	}
	if !slices.Equal(a.Tags(), want) || a.TemperatureClass() != temp || a.DOTHazardClass() != dot {
		t.Fatalf("getters %v %s %d, want %v %s %d", a.Tags(), a.TemperatureClass(), a.DOTHazardClass(), want, temp, dot)
	}
}

// TestDiscrepancyMatchesARationalOracleProp: Discrepancy is true exactly when both values exist and
// |measured - declared| / declared > 1/10 for the volume or the weight, computed with exact
// rationals (a reference oracle), at the bounds and around the 10 % boundary.
func TestDiscrepancyMatchesARationalOracleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		edge := func(label string, maxV int64) int64 {
			return rapid.OneOf(rapid.Int64Range(1, maxV), rapid.SampledFrom([]int64{1, 9, 10, 11, 100, maxV})).Draw(t, label)
		}
		d := mustDims(edge("dl", MaxDimensionMm), edge("dw", MaxDimensionMm), edge("dh", MaxDimensionMm), edge("dg", MaxWeightG))
		near := func(label string, base, maxV int64) int64 {
			v := base + base/10 + rapid.Int64Range(-2, 2).Draw(t, label+"Off")
			if rapid.Bool().Draw(t, label+"Below") {
				v = base - base/10 + rapid.Int64Range(-2, 2).Draw(t, label+"Off2")
			}
			return min(max(v, 1), maxV)
		}
		m := mustDims(d.lengthMm, d.widthMm, d.heightMm, near("mg", d.weightG, MaxWeightG))
		if rapid.Bool().Draw(t, "otherSize") {
			m = mustDims(near("ml", d.lengthMm, MaxDimensionMm), d.widthMm, d.heightMm, m.weightG)
		}
		off := func(declared, measured int64) bool {
			ratio := new(big.Rat).SetFrac(new(big.Int).Abs(big.NewInt(measured-declared)), big.NewInt(declared))
			return ratio.Cmp(big.NewRat(1, 10)) > 0
		}
		vol := func(x UnitDimensions) int64 { return x.lengthMm * x.widthMm * x.heightMm }
		want := off(vol(d), vol(m)) || off(d.weightG, m.weightG)
		meas := RehydrateMeasurement(m, t0, "")
		if got := RehydratePhysicalProfile(&d, &meas).Discrepancy(); got != want {
			t.Fatalf("Discrepancy(declared %+v, measured %+v) = %v, want %v", d, m, got, want)
		}
		if RehydratePhysicalProfile(&d, nil).Discrepancy() || RehydratePhysicalProfile(nil, &meas).Discrepancy() {
			t.Fatal("a profile with one side missing reports a discrepancy")
		}
	})
}

// TestPackLevelBelowIsAStrictOrderProp: Below is irreflexive, asymmetric, transitive and total on
// the four levels (EACH < INNER < CASE < PALLET), and an unknown level is below and above nothing;
// ParsePackLevel accepts exactly the four names.
func TestPackLevelBelowIsAStrictOrderProp(t *testing.T) {
	order := []PackLevel{PackLevelEach, PackLevelInner, PackLevelCase, PackLevelPallet}
	rapid.Check(t, func(t *rapid.T) {
		pick := func(label string) PackLevel {
			return rapid.OneOf(rapid.SampledFrom(order), rapid.SampledFrom(order), rapid.Custom(func(t *rapid.T) PackLevel {
				return PackLevel(rapid.SampledFrom([]string{"", "each", "BOX", "EACH ", "PALLETS"}).Draw(t, "unknown"))
			})).Draw(t, label)
		}
		a, b := pick("a"), pick("b")
		ia, ib := slices.Index(order, a), slices.Index(order, b)
		if want := ia >= 0 && ib >= 0 && ia < ib; a.Below(b) != want {
			t.Fatalf("%q.Below(%q) = %v, want %v", a, b, a.Below(b), want)
		}
		if a.Below(a) || (a.Below(b) && b.Below(a)) {
			t.Fatalf("Below is not strict on %q, %q", a, b)
		}
		parsed, err := ParsePackLevel(string(a))
		if (ia >= 0) != (err == nil) || (err == nil && parsed != a) || (err != nil && !errors.Is(err, ErrInvalidPackLevel)) {
			t.Fatalf("ParsePackLevel(%q) = %q, %v", a, parsed, err)
		}
	})
}

// FuzzNewSKU: any string is either a SKU of 1..64 runes without whitespace, control characters or
// '/' that reads back unchanged, or ErrInvalidSKU.
func FuzzNewSKU(f *testing.F) {
	for _, seed := range []string{"SKU-1", "", "a b", "x/y", "\x00", strings.Repeat("é", MaxSKULength), strings.Repeat("é", MaxSKULength+1), "\u00a0", "\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		sku, err := NewSKU(raw)
		valid := raw != "" && utf8.RuneCountInString(raw) <= MaxSKULength && !strings.ContainsFunc(raw, func(r rune) bool {
			return r == '/' || unicode.IsSpace(r) || unicode.IsControl(r)
		})
		switch {
		case valid && (err != nil || sku.String() != raw):
			t.Fatalf("NewSKU(%q) = %q, %v; want it accepted unchanged", raw, sku, err)
		case !valid && (!errors.Is(err, ErrInvalidSKU) || sku != ""):
			t.Fatalf("NewSKU(%q) = %q, %v; want ErrInvalidSKU", raw, sku, err)
		}
	})
}

// FuzzParseGTIN: any string either parses to a 14-digit GTIN that is not variable measure and
// parses back to itself, or is refused with ErrInvalidGTIN or ErrVariableMeasureUnsupported.
func FuzzParseGTIN(f *testing.F) {
	for _, seed := range []string{"4006381333931", "04006381333931", "40063813339", "4006381333932", "94006381333934", "96385074", "036000291452", "", "abc", "0400638133393１"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		g, err := ParseGTIN(raw)
		if err != nil {
			if !errors.Is(err, ErrInvalidGTIN) && !errors.Is(err, ErrVariableMeasureUnsupported) {
				t.Fatalf("ParseGTIN(%q): untyped error %v", raw, err)
			}
			if !g.IsZero() {
				t.Fatalf("ParseGTIN(%q) refused but answered %s", raw, g)
			}
			return
		}
		s := g.String()
		if len(s) != 14 || strings.TrimLeft(s, "0123456789") != "" || s[0] == '9' || !strings.HasSuffix(s, raw[len(raw)-1:]) {
			t.Fatalf("ParseGTIN(%q) = %q", raw, s)
		}
		if again, err := ParseGTIN(s); err != nil || again != g {
			t.Fatalf("ParseGTIN(%q) = %q, %v; want the same GTIN", s, again, err)
		}
	})
}
