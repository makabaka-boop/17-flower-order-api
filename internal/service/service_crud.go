package service

import (
	"context"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

func (svc *Service) CreateCustomer(ctx context.Context, c *model.Customer) (*model.Customer, error) {
	if strings.TrimSpace(c.Name) == "" {
		return nil, errs.InvalidArgument("customer name is required")
	}
	if err := ValidatePhone(c.Phone); err != nil {
		return nil, err
	}
	if err := svc.store.CreateCustomer(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (svc *Service) GetCustomer(ctx context.Context, id int64) (*model.Customer, error) {
	return svc.store.GetCustomer(ctx, id)
}

func (svc *Service) UpdateCustomer(ctx context.Context, c *model.Customer) (*model.Customer, error) {
	if strings.TrimSpace(c.Name) == "" {
		return nil, errs.InvalidArgument("customer name is required")
	}
	if err := ValidatePhone(c.Phone); err != nil {
		return nil, err
	}
	if err := svc.store.UpdateCustomer(ctx, c); err != nil {
		return nil, err
	}
	return svc.store.GetCustomer(ctx, c.ID)
}

func (svc *Service) ArchiveCustomer(ctx context.Context, id int64) error {
	return svc.store.ArchiveCustomer(ctx, id, time.Now())
}

func (svc *Service) ListCustomers(ctx context.Context, f store.PageFilter) ([]model.Customer, int, error) {
	return svc.store.ListCustomers(ctx, f)
}

func requireName(name, what string) error {
	if strings.TrimSpace(name) == "" {
		return errs.InvalidArgument(what + " name is required")
	}
	return nil
}

func (svc *Service) CreateFlower(ctx context.Context, f *model.Flower) (*model.Flower, error) {
	if err := requireName(f.Name, "flower"); err != nil {
		return nil, err
	}
	if err := svc.store.CreateFlower(ctx, f); err != nil {
		return nil, err
	}
	return f, nil
}

func (svc *Service) GetFlower(ctx context.Context, id int64) (*model.Flower, error) {
	return svc.store.GetFlower(ctx, id)
}

func (svc *Service) UpdateFlower(ctx context.Context, f *model.Flower) (*model.Flower, error) {
	if err := requireName(f.Name, "flower"); err != nil {
		return nil, err
	}
	if err := svc.store.UpdateFlower(ctx, f); err != nil {
		return nil, err
	}
	return svc.store.GetFlower(ctx, f.ID)
}

func (svc *Service) ArchiveFlower(ctx context.Context, id int64) error {
	return svc.store.ArchiveFlower(ctx, id, time.Now())
}

func (svc *Service) ListFlowers(ctx context.Context, f store.PageFilter) ([]model.Flower, int, error) {
	return svc.store.ListFlowers(ctx, f)
}

func validateProduct(p *model.Product) error {
	if err := requireName(p.Name, "product"); err != nil {
		return err
	}
	if p.Price < 0 {
		return errs.InvalidArgument("price must be non-negative")
	}
	if p.Status == "" {
		p.Status = model.ProductOnSale
	}
	if p.Status != model.ProductOnSale && p.Status != model.ProductOffShelf {
		return errs.InvalidArgument("invalid product status")
	}
	return nil
}

func (svc *Service) CreateProduct(ctx context.Context, p *model.Product) (*model.Product, error) {
	if err := validateProduct(p); err != nil {
		return nil, err
	}
	fl, err := svc.store.GetFlower(ctx, p.FlowerID)
	if err != nil {
		return nil, err
	}
	if fl.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("flower is archived")
	}
	p.FlowerName = fl.Name
	if err := svc.store.CreateProduct(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (svc *Service) GetProduct(ctx context.Context, id int64) (*model.Product, error) {
	return svc.store.GetProduct(ctx, id)
}

func (svc *Service) UpdateProduct(ctx context.Context, p *model.Product) (*model.Product, error) {
	if err := validateProduct(p); err != nil {
		return nil, err
	}
	fl, err := svc.store.GetFlower(ctx, p.FlowerID)
	if err != nil {
		return nil, err
	}
	if fl.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("flower is archived")
	}
	p.FlowerName = fl.Name
	if err := svc.store.UpdateProduct(ctx, p); err != nil {
		return nil, err
	}
	return svc.store.GetProduct(ctx, p.ID)
}

func (svc *Service) ArchiveProduct(ctx context.Context, id int64) error {
	return svc.store.ArchiveProduct(ctx, id, time.Now())
}

func (svc *Service) ListProducts(ctx context.Context, f store.PageFilter) ([]model.Product, int, error) {
	return svc.store.ListProducts(ctx, f)
}

func (svc *Service) CreateFlorist(ctx context.Context, f *model.Florist) (*model.Florist, error) {
	if err := requireName(f.Name, "florist"); err != nil {
		return nil, err
	}
	if err := svc.store.CreateFlorist(ctx, f); err != nil {
		return nil, err
	}
	return f, nil
}

func (svc *Service) GetFlorist(ctx context.Context, id int64) (*model.Florist, error) {
	return svc.store.GetFlorist(ctx, id)
}

func (svc *Service) UpdateFlorist(ctx context.Context, f *model.Florist) (*model.Florist, error) {
	if err := requireName(f.Name, "florist"); err != nil {
		return nil, err
	}
	if err := svc.store.UpdateFlorist(ctx, f); err != nil {
		return nil, err
	}
	return svc.store.GetFlorist(ctx, f.ID)
}

func (svc *Service) ArchiveFlorist(ctx context.Context, id int64) error {
	return svc.store.ArchiveFlorist(ctx, id, time.Now())
}

func (svc *Service) ListFlorists(ctx context.Context, f store.PageFilter) ([]model.Florist, int, error) {
	return svc.store.ListFlorists(ctx, f)
}

func (svc *Service) StatsTodayMaking(ctx context.Context) ([]model.ProductionTask, error) {
	return svc.store.StatsTodayMaking(ctx)
}

func (svc *Service) StatsUpcomingDelivery(ctx context.Context, limit int) ([]model.ProductionTask, error) {
	return svc.store.StatsUpcomingDelivery(ctx, limit)
}

func (svc *Service) StatsOutstanding(ctx context.Context) (*model.OutstandingSummary, error) {
	return svc.store.StatsOutstanding(ctx)
}

func (svc *Service) StatsHotProducts(ctx context.Context, limit int) ([]model.ProductStat, error) {
	return svc.store.StatsHotProducts(ctx, limit)
}
