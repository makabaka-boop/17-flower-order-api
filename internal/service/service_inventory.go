package service

import (
	"context"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// service_inventory.go exposes the flower-material inventory endpoints:
// batch stock-in, product recipe maintenance, stock queries, scrap and the
// ledger, plus the low-stock / near-expiry / makable statistics.

const defaultLowStockThreshold = 10
const defaultNearExpiryDays = 3

func (svc *Service) CreatePurchaseBatch(ctx context.Context, b *model.PurchaseBatch) (*model.PurchaseBatch, error) {
	if b == nil {
		return nil, errs.InvalidArgument("purchase batch is required")
	}
	if b.FlowerID <= 0 {
		return nil, errs.InvalidArgument("flower_id is required")
	}
	now := time.Now()
	if b.ExpiryDate.IsZero() {
		return nil, errs.InvalidArgument("expiry_date is required")
	}
	b.ExpiryDate = b.ExpiryDate.UTC().Truncate(24 * time.Hour)
	if err := ValidatePurchaseBatch(b, now); err != nil {
		return nil, err
	}
	fl, err := svc.store.GetFlower(ctx, b.FlowerID)
	if err != nil {
		return nil, err
	}
	if fl.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("flower is archived")
	}
	b.ReceivedAt = now
	if err := svc.store.CreatePurchaseBatch(ctx, b); err != nil {
		return nil, err
	}
	b.FlowerName = fl.Name
	return b, nil
}

func (svc *Service) GetPurchaseBatch(ctx context.Context, id int64) (*model.PurchaseBatch, error) {
	return svc.store.GetPurchaseBatch(ctx, id)
}

func (svc *Service) ListPurchaseBatches(ctx context.Context, f store.BatchFilter) ([]model.PurchaseBatch, int, error) {
	return svc.store.ListPurchaseBatches(ctx, f)
}

// SetProductRecipe replaces a product's recipe. Each flower must exist and not
// be archived; inputs are deduplicated by flower_id.
func (svc *Service) SetProductRecipe(ctx context.Context, productID int64, items []model.RecipeItem) ([]model.RecipeItem, error) {
	p, err := svc.store.GetProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	if p.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("product is archived")
	}
	normalized, err := NormalizeRecipe(items)
	if err != nil {
		return nil, err
	}
	// Validate every flower exists and is active.
	for i := range normalized {
		fl, err := svc.store.GetFlower(ctx, normalized[i].FlowerID)
		if err != nil {
			return nil, err
		}
		if fl.ArchivedAt != nil {
			return nil, errs.FailedPrecondition("recipe flower is archived: " + fl.Name)
		}
		normalized[i].ProductID = productID
		normalized[i].FlowerName = fl.Name
	}
	if err := svc.store.SetProductRecipe(ctx, productID, normalized); err != nil {
		return nil, err
	}
	return svc.store.GetProductRecipe(ctx, productID)
}

func (svc *Service) GetProductRecipe(ctx context.Context, productID int64) ([]model.RecipeItem, error) {
	return svc.store.GetProductRecipe(ctx, productID)
}

func (svc *Service) GetFlowerStock(ctx context.Context, flowerID int64) (*model.FlowerStock, error) {
	st, err := svc.store.GetFlowerStock(ctx, flowerID)
	if err != nil {
		return nil, err
	}
	st.IsLow = st.Available <= defaultLowStockThreshold
	return st, nil
}

func (svc *Service) ListFlowerStock(ctx context.Context, threshold int) ([]model.FlowerStock, error) {
	if threshold < 0 {
		threshold = defaultLowStockThreshold
	}
	return svc.store.ListFlowerStock(ctx, threshold)
}

func (svc *Service) ListLowStock(ctx context.Context, threshold int) ([]model.FlowerStock, error) {
	if threshold < 0 {
		threshold = defaultLowStockThreshold
	}
	all, err := svc.store.ListFlowerStock(ctx, threshold)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, s := range all {
		if s.IsLow {
			out = append(out, s)
		}
	}
	return out, nil
}

func (svc *Service) ListNearExpiry(ctx context.Context, days int) ([]model.NearExpiryBatch, error) {
	if days <= 0 {
		days = defaultNearExpiryDays
	}
	return svc.store.ListNearExpiryBatches(ctx, days)
}

func (svc *Service) ProductMakable(ctx context.Context, productID int64) (*model.ProductMakable, error) {
	p, err := svc.store.GetProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	recipe, err := svc.store.GetProductRecipe(ctx, productID)
	if err != nil {
		return nil, err
	}
	res := &model.ProductMakable{ProductID: productID, ProductName: p.Name}
	if len(recipe) == 0 {
		res.HasRecipe = false
		res.Makable = -1
		return res, nil
	}
	stocks := make(map[int64]int, len(recipe))
	for _, r := range recipe {
		if _, ok := stocks[r.FlowerID]; ok {
			continue
		}
		st, err := svc.store.GetFlowerStock(ctx, r.FlowerID)
		if err != nil {
			return nil, err
		}
		stocks[r.FlowerID] = st.Available
	}
	makable, limiting := ComputeMakable(recipe, stocks)
	res.HasRecipe = true
	res.Makable = makable
	if limiting != 0 {
		if st, err := svc.store.GetFlowerStock(ctx, limiting); err == nil {
			res.LimitingFlower = st.FlowerName
		}
	}
	return res, nil
}

func (svc *Service) CreateScrap(ctx context.Context, sc *model.Scrap) (*model.Scrap, error) {
	if sc == nil {
		return nil, errs.InvalidArgument("scrap is required")
	}
	if sc.BatchID <= 0 {
		return nil, errs.InvalidArgument("batch_id is required")
	}
	if sc.Quantity <= 0 {
		return nil, errs.InvalidArgument("scrap quantity must be positive")
	}
	if strings.TrimSpace(sc.Reason) == "" {
		return nil, errs.InvalidArgument("scrap reason is required")
	}
	if err := svc.store.CreateScrap(ctx, sc); err != nil {
		return nil, err
	}
	svc.log.Info("scrap recorded", "batch_id", sc.BatchID, "quantity", sc.Quantity)
	return sc, nil
}

func (svc *Service) ListScraps(ctx context.Context, f store.ScrapFilter) ([]model.Scrap, int, error) {
	return svc.store.ListScraps(ctx, f)
}

func (svc *Service) ListLedger(ctx context.Context, f store.LedgerFilter) ([]model.StockLedger, int, error) {
	return svc.store.ListLedger(ctx, f)
}
