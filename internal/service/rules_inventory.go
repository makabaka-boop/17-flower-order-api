package service

import (
	"sort"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// rules_inventory.go holds the pure validation and allocation logic for the
// flower-material inventory module so it can be unit-tested without a DB.

// BatchExpiryLayout is the date-only layout used for expiry dates in JSON.
const BatchExpiryLayout = "2006-01-02"

// ValidatePurchaseBatch validates a stock-in batch: quantity must be positive,
// unit cost non-negative, and the expiry date must be set and not already past.
func ValidatePurchaseBatch(b *model.PurchaseBatch, now time.Time) error {
	if b == nil {
		return errs.InvalidArgument("purchase batch is required")
	}
	if b.Quantity <= 0 {
		return errs.InvalidArgument("batch quantity must be positive")
	}
	if b.UnitCost < 0 {
		return errs.InvalidArgument("batch unit cost must be non-negative")
	}
	if b.ExpiryDate.IsZero() {
		return errs.InvalidArgument("batch expiry date is required")
	}
	// A batch received now cannot already be expired.
	if b.ExpiryDate.Before(now.UTC().Truncate(24 * time.Hour)) {
		return errs.InvalidArgument("batch expiry date must not be in the past")
	}
	return nil
}

// ValidateRecipeItem validates a single recipe line.
func ValidateRecipeItem(it model.RecipeItem) error {
	if it.FlowerID <= 0 {
		return errs.InvalidArgument("recipe flower_id is required")
	}
	if it.Quantity <= 0 {
		return errs.InvalidArgument("recipe quantity must be positive")
	}
	return nil
}

// NormalizeRecipe deduplicates recipe items by flower_id (keeping the last
// quantity) and validates each line. The returned slice is stable by flower_id.
func NormalizeRecipe(items []model.RecipeItem) ([]model.RecipeItem, error) {
	seen := make(map[int64]int, len(items))
	out := make([]model.RecipeItem, 0, len(items))
	for _, it := range items {
		if err := ValidateRecipeItem(it); err != nil {
			return nil, err
		}
		if idx, ok := seen[it.FlowerID]; ok {
			out[idx].Quantity = it.Quantity
			continue
		}
		seen[it.FlowerID] = len(out)
		out = append(out, it)
	}
	return out, nil
}

// FEFOInput is a batch candidate for first-expiry-first-out allocation.
type FEFOInput struct {
	ID         int64
	Available  int
	ExpiryDate time.Time
}

// BatchAllocation is the amount taken from a single batch.
type BatchAllocation struct {
	BatchID  int64
	Quantity int
}

// AllocateFEFO allocates required units across batches, consuming earlier
// expiry batches first (ties broken by id). The last batch may be partially
// consumed. Returns a FailedPrecondition error when demand exceeds supply.
func AllocateFEFO(batches []FEFOInput, required int) ([]BatchAllocation, error) {
	if required <= 0 {
		return nil, nil
	}
	sorted := make([]FEFOInput, len(batches))
	copy(sorted, batches)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].ExpiryDate.Equal(sorted[j].ExpiryDate) {
			return sorted[i].ExpiryDate.Before(sorted[j].ExpiryDate)
		}
		return sorted[i].ID < sorted[j].ID
	})
	var total int
	for _, b := range sorted {
		total += b.Available
	}
	if total < required {
		return nil, errs.FailedPrecondition("insufficient available stock")
	}
	allocs := make([]BatchAllocation, 0, len(sorted))
	need := required
	for _, b := range sorted {
		if need <= 0 {
			break
		}
		take := b.Available
		if take > need {
			take = need
		}
		if take > 0 {
			allocs = append(allocs, BatchAllocation{BatchID: b.ID, Quantity: take})
			need -= take
		}
	}
	return allocs, nil
}

// ComputeMakable returns how many whole units of a product can be built from
// the given available stock per flower. With no recipe it returns -1
// (unconstrained) and an empty limiting flower. Otherwise it returns the
// minimum floor(stock/recipe_qty) across all recipe lines and the flower_id
// that caps it.
func ComputeMakable(recipe []model.RecipeItem, stocks map[int64]int) (int, int64) {
	if len(recipe) == 0 {
		return -1, 0
	}
	makable := -1
	var limiting int64
	for _, r := range recipe {
		have := stocks[r.FlowerID]
		cap := have / r.Quantity
		if makable == -1 || cap < makable {
			makable = cap
			limiting = r.FlowerID
		}
	}
	return makable, limiting
}

// RequirementsFor computes the per-flower material demand for producing
// quantity units of a product given its recipe.
func RequirementsFor(recipe []model.RecipeItem, quantity int) []store.FlowerRequirement {
	reqs := make([]store.FlowerRequirement, 0, len(recipe))
	for _, r := range recipe {
		if r.Quantity > 0 {
			reqs = append(reqs, store.FlowerRequirement{FlowerID: r.FlowerID, Quantity: r.Quantity * quantity})
		}
	}
	return reqs
}
