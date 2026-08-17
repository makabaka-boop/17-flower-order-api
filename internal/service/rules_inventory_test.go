package service

import (
	"testing"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

func TestValidatePurchaseBatch(t *testing.T) {
	today := time.Date(2026, 8, 17, 0, 0, 0, 0, time.UTC)
	now := today.Add(5 * time.Hour)
	for _, c := range []struct {
		name string
		b    *model.PurchaseBatch
		want bool
	}{
		{"valid", &model.PurchaseBatch{Quantity: 10, UnitCost: 200, ExpiryDate: today.Add(48 * time.Hour)}, true},
		{"zero quantity", &model.PurchaseBatch{Quantity: 0, UnitCost: 200, ExpiryDate: today.Add(48 * time.Hour)}, false},
		{"neg quantity", &model.PurchaseBatch{Quantity: -1, UnitCost: 200, ExpiryDate: today.Add(48 * time.Hour)}, false},
		{"neg cost", &model.PurchaseBatch{Quantity: 10, UnitCost: -5, ExpiryDate: today.Add(48 * time.Hour)}, false},
		{"missing expiry", &model.PurchaseBatch{Quantity: 10, UnitCost: 200}, false},
		{"past expiry", &model.PurchaseBatch{Quantity: 10, UnitCost: 200, ExpiryDate: today.Add(-24 * time.Hour)}, false},
		{"zero cost ok", &model.PurchaseBatch{Quantity: 10, UnitCost: 0, ExpiryDate: today.Add(48 * time.Hour)}, true},
		{"expiry today ok", &model.PurchaseBatch{Quantity: 10, UnitCost: 0, ExpiryDate: today}, true},
		{"nil", nil, false},
	} {
		err := ValidatePurchaseBatch(c.b, now)
		if (err == nil) != c.want {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.want)
		}
		if err != nil && errs.As(err).Code != errs.CodeInvalidArgument {
			t.Errorf("%s: code=%q want INVALID_ARGUMENT", c.name, errs.As(err).Code)
		}
	}
}

func TestValidateRecipeItem(t *testing.T) {
	for _, c := range []struct {
		it   model.RecipeItem
		want bool
	}{
		{model.RecipeItem{FlowerID: 1, Quantity: 3}, true},
		{model.RecipeItem{FlowerID: 0, Quantity: 3}, false},
		{model.RecipeItem{FlowerID: 1, Quantity: 0}, false},
		{model.RecipeItem{FlowerID: 1, Quantity: -2}, false},
	} {
		err := ValidateRecipeItem(c.it)
		if (err == nil) != c.want {
			t.Errorf("item %+v: err=%v want ok=%v", c.it, err, c.want)
		}
	}
}

func TestNormalizeRecipe(t *testing.T) {
	in := []model.RecipeItem{
		{FlowerID: 1, Quantity: 2},
		{FlowerID: 2, Quantity: 0}, // invalid
	}
	if _, err := NormalizeRecipe(in); err == nil {
		t.Error("expected error for zero quantity")
	}
	got, err := NormalizeRecipe([]model.RecipeItem{
		{FlowerID: 1, Quantity: 2},
		{FlowerID: 1, Quantity: 5}, // dedup keeps last quantity
		{FlowerID: 2, Quantity: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d want 2", len(got))
	}
	if got[0].Quantity != 5 || got[1].Quantity != 3 {
		t.Errorf("quantities=%v want [5 3]", []int{got[0].Quantity, got[1].Quantity})
	}
}

func TestAllocateFEFO(t *testing.T) {
	day := time.Date(2026, 8, 17, 0, 0, 0, 0, time.UTC)
	batches := []FEFOInput{
		{ID: 3, Available: 5, ExpiryDate: day.Add(72 * time.Hour)},
		{ID: 1, Available: 4, ExpiryDate: day.Add(24 * time.Hour)}, // earliest
		{ID: 2, Available: 3, ExpiryDate: day.Add(48 * time.Hour)},
	}

	// Exact fit across first two batches (earliest first): 4 then 3.
	allocs, err := AllocateFEFO(batches, 7)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(allocs) != 2 || allocs[0].BatchID != 1 || allocs[0].Quantity != 4 ||
		allocs[1].BatchID != 2 || allocs[1].Quantity != 3 {
		t.Errorf("allocs=%+v want [{1 4}{2 3}]", allocs)
	}

	// Partial consumption of the third batch.
	allocs, err = AllocateFEFO(batches, 9)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(allocs) != 3 || allocs[2].BatchID != 3 || allocs[2].Quantity != 2 {
		t.Errorf("allocs=%+v want third partial {3 2}", allocs)
	}

	// Insufficient stock.
	if _, err := AllocateFEFO(batches, 100); err == nil {
		t.Error("expected insufficient error")
	} else if errs.As(err).Code != errs.CodeFailedPrecondition {
		t.Errorf("code=%q want FAILED_PRECONDITION", errs.As(err).Code)
	}

	// Zero requirement returns nil, nil.
	got, err := AllocateFEFO(batches, 0)
	if err != nil || got != nil {
		t.Errorf("zero req: got=%v err=%v want nil,nil", got, err)
	}

	// Tie on expiry broken by id ascending.
	tie := []FEFOInput{
		{ID: 5, Available: 2, ExpiryDate: day},
		{ID: 4, Available: 2, ExpiryDate: day},
	}
	allocs, err = AllocateFEFO(tie, 2)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(allocs) != 1 || allocs[0].BatchID != 4 {
		t.Errorf("tie allocs=%+v want [{4 2}]", allocs)
	}
}

func TestComputeMakable(t *testing.T) {
	// No recipe => unconstrained (-1).
	m, lim := ComputeMakable(nil, map[int64]int{1: 100})
	if m != -1 || lim != 0 {
		t.Errorf("no recipe: makable=%d limiting=%d want -1,0", m, lim)
	}

	recipe := []model.RecipeItem{
		{FlowerID: 1, Quantity: 2}, // 5 units: 9/2=4
		{FlowerID: 2, Quantity: 3}, // 7 units: 10/3=3 -> limiting
		{FlowerID: 3, Quantity: 1}, // 2 units: 20/1=20
	}
	stocks := map[int64]int{1: 9, 2: 10, 3: 20}
	m, lim = ComputeMakable(recipe, stocks)
	if m != 3 || lim != 2 {
		t.Errorf("makable=%d limiting=%d want 3,2", m, lim)
	}

	// A missing stock entry is treated as zero and limits to 0.
	stocks2 := map[int64]int{1: 9, 3: 20} // flower 2 absent
	m, lim = ComputeMakable(recipe, stocks2)
	if m != 0 || lim != 2 {
		t.Errorf("missing stock: makable=%d limiting=%d want 0,2", m, lim)
	}
}

func TestRequirementsFor(t *testing.T) {
	recipe := []model.RecipeItem{
		{FlowerID: 1, Quantity: 2},
		{FlowerID: 2, Quantity: 5},
	}
	reqs := RequirementsFor(recipe, 3)
	if len(reqs) != 2 {
		t.Fatalf("len=%d want 2", len(reqs))
	}
	if reqs[0].Quantity != 6 || reqs[1].Quantity != 15 {
		t.Errorf("reqs=%+v want [6 15]", []int{reqs[0].Quantity, reqs[1].Quantity})
	}
	if len(RequirementsFor(nil, 3)) != 0 {
		t.Error("nil recipe should yield empty requirements")
	}
}
