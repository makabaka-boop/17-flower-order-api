package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

type PromotionInput struct {
	Name            string    `json:"name"`
	Type            string    `json:"type"`
	ThresholdAmount int64     `json:"threshold_amount"`
	DiscountValue   int64     `json:"discount_value"`
	StartsAt        time.Time `json:"starts_at"`
	EndsAt          time.Time `json:"ends_at"`
	TotalLimit      int       `json:"total_limit"`
	PerUserLimit    int       `json:"per_user_limit"`
	Enabled         bool      `json:"enabled"`
	ProductIDs      []int64   `json:"product_ids"`
}
type PromotionUpdateInput struct {
	PromotionInput
	Version int `json:"version"`
}
type CouponTemplateInput struct {
	PromotionID  int64     `json:"promotion_id"`
	Name         string    `json:"name"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	TotalLimit   int       `json:"total_limit"`
	PerUserLimit int       `json:"per_user_limit"`
	Enabled      bool      `json:"enabled"`
}
type CouponTemplateUpdateInput struct {
	CouponTemplateInput
	Version int `json:"version"`
}

func validatePromotion(in PromotionInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return errs.InvalidArgument("promotion name is required")
	}
	if in.Type != model.PromotionFullReduction && in.Type != model.PromotionDiscount && in.Type != model.PromotionFixed {
		return errs.InvalidArgument("invalid promotion type")
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
		return errs.InvalidArgument("promotion time range is invalid")
	}
	if in.ThresholdAmount < 0 || in.DiscountValue <= 0 || in.TotalLimit <= 0 || in.PerUserLimit <= 0 || len(in.ProductIDs) == 0 {
		return errs.InvalidArgument("promotion limits, value and products are required")
	}
	if in.Type == model.PromotionDiscount && in.DiscountValue >= 10000 {
		return errs.InvalidArgument("discount value must be below 10000")
	}
	return nil
}
func validateTemplate(in CouponTemplateInput) error {
	if in.PromotionID <= 0 || strings.TrimSpace(in.Name) == "" || in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt) || in.TotalLimit <= 0 || in.PerUserLimit <= 0 {
		return errs.InvalidArgument("coupon template fields are invalid")
	}
	return nil
}
func idsUnique(ids []int64) bool {
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (svc *Service) CreatePromotion(ctx context.Context, in PromotionInput) (*model.Promotion, error) {
	if err := validatePromotion(in); err != nil {
		return nil, err
	}
	if !idsUnique(in.ProductIDs) {
		return nil, errs.InvalidArgument("product ids must be unique and positive")
	}
	prods, err := svc.store.GetProductsByIDs(ctx, in.ProductIDs)
	if err != nil {
		return nil, err
	}
	if len(prods) != len(in.ProductIDs) {
		return nil, errs.NotFound("promotion product not found")
	}
	conflict, err := svc.store.PromotionHasConflict(ctx, 0, in.ProductIDs, in.StartsAt, in.EndsAt)
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, errs.Conflict("promotion time conflicts on a product")
	}
	p := &model.Promotion{Name: in.Name, Type: in.Type, ThresholdAmount: in.ThresholdAmount, DiscountValue: in.DiscountValue, StartsAt: in.StartsAt, EndsAt: in.EndsAt, TotalLimit: in.TotalLimit, PerUserLimit: in.PerUserLimit, Enabled: in.Enabled}
	if err := svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.CreatePromotion(ctx, p); err != nil {
			return err
		}
		return s.SetPromotionProducts(ctx, p.ID, in.ProductIDs)
	}); err != nil {
		return nil, err
	}
	return svc.store.GetPromotion(ctx, p.ID)
}
func (svc *Service) GetPromotion(ctx context.Context, id int64) (*model.Promotion, error) {
	return svc.store.GetPromotion(ctx, id)
}
func (svc *Service) UpdatePromotion(ctx context.Context, id int64, in PromotionUpdateInput) (*model.Promotion, error) {
	if err := validatePromotion(in.PromotionInput); err != nil {
		return nil, err
	}
	if !idsUnique(in.ProductIDs) {
		return nil, errs.InvalidArgument("product ids must be unique and positive")
	}
	prods, err := svc.store.GetProductsByIDs(ctx, in.ProductIDs)
	if err != nil {
		return nil, err
	}
	if len(prods) != len(in.ProductIDs) {
		return nil, errs.NotFound("promotion product not found")
	}
	conflict, err := svc.store.PromotionHasConflict(ctx, id, in.ProductIDs, in.StartsAt, in.EndsAt)
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, errs.Conflict("promotion time conflicts on a product")
	}
	p := &model.Promotion{ID: id, Name: in.Name, Type: in.Type, ThresholdAmount: in.ThresholdAmount, DiscountValue: in.DiscountValue, StartsAt: in.StartsAt, EndsAt: in.EndsAt, TotalLimit: in.TotalLimit, PerUserLimit: in.PerUserLimit, Enabled: in.Enabled, Version: in.Version}
	if err := svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdatePromotion(ctx, p); err != nil {
			return err
		}
		return s.SetPromotionProducts(ctx, id, in.ProductIDs)
	}); err != nil {
		return nil, err
	}
	return svc.store.GetPromotion(ctx, id)
}
func (svc *Service) ArchivePromotion(ctx context.Context, id, version int64) error {
	return svc.store.ArchivePromotion(ctx, id, int(version), time.Now())
}
func (svc *Service) ListPromotions(ctx context.Context, f store.PromotionFilter) ([]model.Promotion, int, error) {
	return svc.store.ListPromotions(ctx, f)
}
func (svc *Service) SetPromotionProducts(ctx context.Context, id int64, ids []int64) (*model.Promotion, error) {
	if len(ids) == 0 || !idsUnique(ids) {
		return nil, errs.InvalidArgument("product ids must be unique and positive")
	}
	p, err := svc.store.GetPromotion(ctx, id)
	if err != nil {
		return nil, err
	}
	conflict, err := svc.store.PromotionHasConflict(ctx, id, ids, p.StartsAt, p.EndsAt)
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, errs.Conflict("promotion time conflicts on a product")
	}
	if err := svc.store.SetPromotionProducts(ctx, id, ids); err != nil {
		return nil, err
	}
	return svc.store.GetPromotion(ctx, id)
}

func (svc *Service) CreateCouponTemplate(ctx context.Context, in CouponTemplateInput) (*model.CouponTemplate, error) {
	if err := validateTemplate(in); err != nil {
		return nil, err
	}
	p, err := svc.store.GetPromotion(ctx, in.PromotionID)
	if err != nil {
		return nil, err
	}
	if in.StartsAt.Before(p.StartsAt) || in.EndsAt.After(p.EndsAt) {
		return nil, errs.InvalidArgument("template period must be within promotion period")
	}
	t := &model.CouponTemplate{PromotionID: in.PromotionID, Name: in.Name, StartsAt: in.StartsAt, EndsAt: in.EndsAt, TotalLimit: in.TotalLimit, PerUserLimit: in.PerUserLimit, Enabled: in.Enabled}
	if err := svc.store.CreateCouponTemplate(ctx, t); err != nil {
		return nil, err
	}
	return svc.store.GetCouponTemplate(ctx, t.ID)
}
func (svc *Service) GetCouponTemplate(ctx context.Context, id int64) (*model.CouponTemplate, error) {
	return svc.store.GetCouponTemplate(ctx, id)
}
func (svc *Service) UpdateCouponTemplate(ctx context.Context, id int64, in CouponTemplateUpdateInput) (*model.CouponTemplate, error) {
	if err := validateTemplate(in.CouponTemplateInput); err != nil {
		return nil, err
	}
	t := &model.CouponTemplate{ID: id, PromotionID: in.PromotionID, Name: in.Name, StartsAt: in.StartsAt, EndsAt: in.EndsAt, TotalLimit: in.TotalLimit, PerUserLimit: in.PerUserLimit, Enabled: in.Enabled, Version: in.Version}
	if err := svc.store.UpdateCouponTemplate(ctx, t); err != nil {
		return nil, err
	}
	return svc.store.GetCouponTemplate(ctx, id)
}
func (svc *Service) ArchiveCouponTemplate(ctx context.Context, id, version int64) error {
	return svc.store.ArchiveCouponTemplate(ctx, id, int(version), time.Now())
}
func (svc *Service) ListCouponTemplates(ctx context.Context, f store.PromotionFilter) ([]model.CouponTemplate, int, error) {
	return svc.store.ListCouponTemplates(ctx, f)
}
func (svc *Service) ClaimCoupon(ctx context.Context, templateID, customerID int64) (*model.UserCoupon, error) {
	code := fmt.Sprintf("FC-%d-%d", customerID, time.Now().UnixNano())
	var c *model.UserCoupon
	err := svc.store.Tx(ctx, func(s store.Store) error {
		var err error
		c, err = s.IssueCoupon(ctx, templateID, customerID, code, "claim", time.Now())
		return err
	})
	return c, err
}
func (svc *Service) IssueCoupon(ctx context.Context, templateID, customerID int64) (*model.UserCoupon, error) {
	code := fmt.Sprintf("FI-%d-%d", customerID, time.Now().UnixNano())
	var c *model.UserCoupon
	err := svc.store.Tx(ctx, func(s store.Store) error {
		var err error
		c, err = s.IssueCoupon(ctx, templateID, customerID, code, "issue", time.Now())
		return err
	})
	return c, err
}
func (svc *Service) ListCoupons(ctx context.Context, f store.CouponFilter) ([]model.UserCoupon, int, error) {
	return svc.store.ListCoupons(ctx, f)
}
func (svc *Service) RevokeCoupon(ctx context.Context, id int64) error {
	return svc.store.RevokeCoupon(ctx, id, time.Now())
}
func (svc *Service) RedeemCoupon(ctx context.Context, orderID int64) (*model.OrderDiscount, error) {
	o, err := svc.GetOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if o.Order.ProcessStatus != model.OrderCompleted {
		return nil, errs.FailedPrecondition("only completed orders can redeem a coupon")
	}
	if err := svc.store.FinalizeOrderCoupon(ctx, orderID, time.Now()); err != nil {
		return nil, err
	}
	return svc.store.GetOrderDiscount(ctx, orderID)
}
func (svc *Service) ListCouponUsage(ctx context.Context, f store.CouponFilter) ([]model.CouponUsage, int, error) {
	return svc.store.ListCouponUsage(ctx, f)
}
func (svc *Service) StatsPromotions(ctx context.Context, limit int) ([]model.PromotionStat, error) {
	return svc.store.StatsPromotions(ctx, limit)
}
func (svc *Service) StatsPromotionProducts(ctx context.Context, limit int) ([]model.PromotionProductStat, error) {
	return svc.store.StatsPromotionProducts(ctx, limit)
}
