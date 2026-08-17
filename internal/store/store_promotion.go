package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

const promotionCols = `id,name,type,threshold_amount,discount_value,starts_at,ends_at,total_limit,per_user_limit,enabled,archived_at,version,created_at,updated_at`

func scanPromotion(r scanner) (*model.Promotion, error) {
	p := &model.Promotion{}
	err := r.Scan(&p.ID, &p.Name, &p.Type, &p.ThresholdAmount, &p.DiscountValue, &p.StartsAt, &p.EndsAt,
		&p.TotalLimit, &p.PerUserLimit, &p.Enabled, &p.ArchivedAt, &p.Version, &p.CreatedAt, &p.UpdatedAt)
	return p, notFoundOrErr(err)
}

func (s *pgxStore) CreatePromotion(ctx context.Context, p *model.Promotion) error {
	return s.q.QueryRowContext(ctx, `INSERT INTO promotions(name,type,threshold_amount,discount_value,starts_at,ends_at,total_limit,per_user_limit,enabled)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id,version,created_at,updated_at`, p.Name, p.Type,
		p.ThresholdAmount, p.DiscountValue, p.StartsAt, p.EndsAt, p.TotalLimit, p.PerUserLimit, p.Enabled).
		Scan(&p.ID, &p.Version, &p.CreatedAt, &p.UpdatedAt)
}

func (s *pgxStore) loadPromotionProducts(ctx context.Context, p *model.Promotion) error {
	rows, err := s.q.QueryContext(ctx, `SELECT product_id FROM promotion_products WHERE promotion_id=$1 ORDER BY product_id`, p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.ProductIDs = []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		p.ProductIDs = append(p.ProductIDs, id)
	}
	return rows.Err()
}

func (s *pgxStore) GetPromotion(ctx context.Context, id int64) (*model.Promotion, error) {
	p, err := scanPromotion(s.q.QueryRowContext(ctx, `SELECT `+promotionCols+` FROM promotions WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	if err := s.loadPromotionProducts(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *pgxStore) UpdatePromotion(ctx context.Context, p *model.Promotion) error {
	err := s.q.QueryRowContext(ctx, `UPDATE promotions SET name=$1,type=$2,threshold_amount=$3,discount_value=$4,starts_at=$5,ends_at=$6,total_limit=$7,per_user_limit=$8,enabled=$9,version=version+1,updated_at=now()
		WHERE id=$10 AND version=$11 AND archived_at IS NULL RETURNING version,updated_at`, p.Name, p.Type, p.ThresholdAmount, p.DiscountValue, p.StartsAt, p.EndsAt, p.TotalLimit, p.PerUserLimit, p.Enabled, p.ID, p.Version).Scan(&p.Version, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.Conflict("promotion version mismatch or archived")
	}
	return err
}

func (s *pgxStore) ArchivePromotion(ctx context.Context, id int64, version int, now time.Time) error {
	res, err := s.q.ExecContext(ctx, `UPDATE promotions SET archived_at=$1,enabled=false,version=version+1,updated_at=$1 WHERE id=$2 AND version=$3 AND archived_at IS NULL`, now, id, version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Conflict("promotion version mismatch or archived")
	}
	return nil
}

func (s *pgxStore) ListPromotions(ctx context.Context, f PromotionFilter) ([]model.Promotion, int, error) {
	conds, args := []string{"archived_at IS NULL"}, []any{}
	if f.Type != "" {
		args = append(args, f.Type)
		conds = append(conds, fmt.Sprintf("type=$%d", len(args)))
	}
	if f.Enabled != "" {
		args = append(args, f.Enabled == "true")
		conds = append(conds, fmt.Sprintf("enabled=$%d", len(args)))
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM promotions"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM promotions%s ORDER BY id DESC LIMIT $%d OFFSET $%d`, promotionCols, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.Promotion, error) {
		p, e := scanPromotion(r)
		if e != nil {
			return model.Promotion{}, e
		}
		return *p, nil
	})
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		if err := s.loadPromotionProducts(ctx, &items[i]); err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

func (s *pgxStore) SetPromotionProducts(ctx context.Context, promotionID int64, productIDs []int64) error {
	if _, err := s.q.ExecContext(ctx, `DELETE FROM promotion_products WHERE promotion_id=$1`, promotionID); err != nil {
		return err
	}
	for _, id := range productIDs {
		if _, err := s.q.ExecContext(ctx, `INSERT INTO promotion_products(promotion_id,product_id) VALUES($1,$2)`, promotionID, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *pgxStore) PromotionHasConflict(ctx context.Context, excludeID int64, productIDs []int64, startsAt, endsAt time.Time) (bool, error) {
	if len(productIDs) == 0 {
		return false, nil
	}
	args := make([]any, 0, len(productIDs)+3)
	args = append(args, excludeID, startsAt, endsAt)
	ph := make([]string, len(productIDs))
	for i, id := range productIDs {
		args = append(args, id)
		ph[i] = fmt.Sprintf("$%d", len(args))
	}
	q := `SELECT EXISTS(SELECT 1 FROM promotions p JOIN promotion_products pp ON pp.promotion_id=p.id WHERE p.id<>$1 AND p.archived_at IS NULL AND p.enabled AND p.starts_at<$3 AND p.ends_at>$2 AND pp.product_id IN (` + strings.Join(ph, ",") + `))`
	var exists bool
	return exists, s.q.QueryRowContext(ctx, q, args...).Scan(&exists)
}

const templateCols = `id,promotion_id,name,starts_at,ends_at,total_limit,issued,per_user_limit,enabled,archived_at,version,created_at,updated_at`

func scanTemplate(r scanner) (*model.CouponTemplate, error) {
	t := &model.CouponTemplate{}
	err := r.Scan(&t.ID, &t.PromotionID, &t.Name, &t.StartsAt, &t.EndsAt, &t.TotalLimit, &t.Issued, &t.PerUserLimit, &t.Enabled, &t.ArchivedAt, &t.Version, &t.CreatedAt, &t.UpdatedAt)
	return t, notFoundOrErr(err)
}
func (s *pgxStore) CreateCouponTemplate(ctx context.Context, t *model.CouponTemplate) error {
	return s.q.QueryRowContext(ctx, `INSERT INTO coupon_templates(promotion_id,name,starts_at,ends_at,total_limit,per_user_limit,enabled) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id,issued,version,created_at,updated_at`, t.PromotionID, t.Name, t.StartsAt, t.EndsAt, t.TotalLimit, t.PerUserLimit, t.Enabled).Scan(&t.ID, &t.Issued, &t.Version, &t.CreatedAt, &t.UpdatedAt)
}
func (s *pgxStore) GetCouponTemplate(ctx context.Context, id int64) (*model.CouponTemplate, error) {
	return scanTemplate(s.q.QueryRowContext(ctx, `SELECT `+templateCols+` FROM coupon_templates WHERE id=$1`, id))
}
func (s *pgxStore) UpdateCouponTemplate(ctx context.Context, t *model.CouponTemplate) error {
	err := s.q.QueryRowContext(ctx, `UPDATE coupon_templates SET promotion_id=$1,name=$2,starts_at=$3,ends_at=$4,total_limit=$5,per_user_limit=$6,enabled=$7,version=version+1,updated_at=now() WHERE id=$8 AND version=$9 AND archived_at IS NULL RETURNING issued,version,updated_at`, t.PromotionID, t.Name, t.StartsAt, t.EndsAt, t.TotalLimit, t.PerUserLimit, t.Enabled, t.ID, t.Version).Scan(&t.Issued, &t.Version, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.Conflict("coupon template version mismatch or archived")
	}
	return err
}
func (s *pgxStore) ArchiveCouponTemplate(ctx context.Context, id int64, version int, now time.Time) error {
	res, err := s.q.ExecContext(ctx, `UPDATE coupon_templates SET archived_at=$1,enabled=false,version=version+1,updated_at=$1 WHERE id=$2 AND version=$3 AND archived_at IS NULL`, now, id, version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Conflict("coupon template version mismatch or archived")
	}
	return nil
}
func (s *pgxStore) ListCouponTemplates(ctx context.Context, f PromotionFilter) ([]model.CouponTemplate, int, error) {
	where := " WHERE archived_at IS NULL"
	args := []any{}
	if f.Enabled != "" {
		args = append(args, f.Enabled == "true")
		where += fmt.Sprintf(" AND enabled=$%d", len(args))
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM coupon_templates"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM coupon_templates%s ORDER BY id DESC LIMIT $%d OFFSET $%d`, templateCols, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.CouponTemplate, error) {
		t, e := scanTemplate(r)
		if e != nil {
			return model.CouponTemplate{}, e
		}
		return *t, nil
	})
	return items, total, err
}

const couponCols = `id,template_id,customer_id,code,status,order_id,locked_at,used_at,created_at,updated_at`

func scanCoupon(r scanner) (*model.UserCoupon, error) {
	c := &model.UserCoupon{}
	var oid sql.NullInt64
	var locked, used sql.NullTime
	err := r.Scan(&c.ID, &c.TemplateID, &c.CustomerID, &c.Code, &c.Status, &oid, &locked, &used, &c.CreatedAt, &c.UpdatedAt)
	c.OrderID = ptrInt64(oid)
	c.LockedAt = ptrTime(locked)
	c.UsedAt = ptrTime(used)
	return c, notFoundOrErr(err)
}
func (s *pgxStore) IssueCoupon(ctx context.Context, templateID, customerID int64, code, action string, now time.Time) (*model.UserCoupon, error) {
	t, err := scanTemplate(s.q.QueryRowContext(ctx, `SELECT `+templateCols+` FROM coupon_templates WHERE id=$1 FOR UPDATE`, templateID))
	if err != nil {
		return nil, err
	}
	if !t.Enabled || t.ArchivedAt != nil || now.Before(t.StartsAt) || !now.Before(t.EndsAt) {
		return nil, errs.FailedPrecondition("coupon template is not active")
	}
	if t.Issued >= t.TotalLimit {
		return nil, errs.FailedPrecondition("coupon template issuance exhausted")
	}
	var count int
	if err := s.q.QueryRowContext(ctx, `SELECT count(*) FROM user_coupons WHERE template_id=$1 AND customer_id=$2`, templateID, customerID).Scan(&count); err != nil {
		return nil, err
	}
	limit := t.PerUserLimit
	if limit > 0 && count >= limit {
		return nil, errs.FailedPrecondition("customer coupon limit reached")
	}
	c := &model.UserCoupon{TemplateID: templateID, CustomerID: customerID, Code: code, Status: model.CouponAvailable}
	if err := s.q.QueryRowContext(ctx, `INSERT INTO user_coupons(template_id,customer_id,code) VALUES($1,$2,$3) RETURNING id,created_at,updated_at`, templateID, customerID, code).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	if _, err := s.q.ExecContext(ctx, `UPDATE coupon_templates SET issued=issued+1,updated_at=$1 WHERE id=$2`, now, templateID); err != nil {
		return nil, err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO coupon_usage_records(coupon_id,customer_id,action,created_at) VALUES($1,$2,$3,$4)`, c.ID, customerID, action, now)
	return c, err
}
func (s *pgxStore) GetCoupon(ctx context.Context, id int64, lock bool) (*model.UserCoupon, *model.CouponTemplate, *model.Promotion, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE OF uc"
	}
	row := s.q.QueryRowContext(ctx, `SELECT uc.`+strings.ReplaceAll(couponCols, `,`, `,uc.`)+`,`+`ct.`+strings.ReplaceAll(templateCols, `,`, `,ct.`)+`,`+`p.`+strings.ReplaceAll(promotionCols, `,`, `,p.`)+` FROM user_coupons uc JOIN coupon_templates ct ON ct.id=uc.template_id JOIN promotions p ON p.id=ct.promotion_id WHERE uc.id=$1`+suffix, id)
	c := &model.UserCoupon{}
	t := &model.CouponTemplate{}
	p := &model.Promotion{}
	var oid sql.NullInt64
	var locked, used, ta, pa sql.NullTime
	err := row.Scan(&c.ID, &c.TemplateID, &c.CustomerID, &c.Code, &c.Status, &oid, &locked, &used, &c.CreatedAt, &c.UpdatedAt, &t.ID, &t.PromotionID, &t.Name, &t.StartsAt, &t.EndsAt, &t.TotalLimit, &t.Issued, &t.PerUserLimit, &t.Enabled, &ta, &t.Version, &t.CreatedAt, &t.UpdatedAt, &p.ID, &p.Name, &p.Type, &p.ThresholdAmount, &p.DiscountValue, &p.StartsAt, &p.EndsAt, &p.TotalLimit, &p.PerUserLimit, &p.Enabled, &pa, &p.Version, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, nil, nil, notFoundOrErr(err)
	}
	c.OrderID = ptrInt64(oid)
	c.LockedAt = ptrTime(locked)
	c.UsedAt = ptrTime(used)
	t.ArchivedAt = ptrTime(ta)
	p.ArchivedAt = ptrTime(pa)
	if err := s.loadPromotionProducts(ctx, p); err != nil {
		return nil, nil, nil, err
	}
	return c, t, p, nil
}
func (s *pgxStore) ListCoupons(ctx context.Context, f CouponFilter) ([]model.UserCoupon, int, error) {
	conds, args := []string{"1=1"}, []any{}
	add := func(c string, v any) { args = append(args, v); conds = append(conds, fmt.Sprintf(c, len(args))) }
	if f.CustomerID != 0 {
		add("customer_id=$%d", f.CustomerID)
	}
	if f.TemplateID != 0 {
		add("template_id=$%d", f.TemplateID)
	}
	if f.Status != "" {
		add("status=$%d", f.Status)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM user_coupons"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM user_coupons%s ORDER BY id DESC LIMIT $%d OFFSET $%d`, couponCols, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.UserCoupon, error) {
		c, e := scanCoupon(r)
		if e != nil {
			return model.UserCoupon{}, e
		}
		return *c, nil
	})
	return items, total, err
}
func (s *pgxStore) RevokeCoupon(ctx context.Context, id int64, now time.Time) error {
	c, _, _, err := s.GetCoupon(ctx, id, true)
	if err != nil {
		return err
	}
	if c.Status != model.CouponAvailable {
		return errs.FailedPrecondition("only available coupons can be revoked")
	}
	if _, err := s.q.ExecContext(ctx, `UPDATE user_coupons SET status='revoked',updated_at=$1 WHERE id=$2`, now, id); err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO coupon_usage_records(coupon_id,customer_id,action,created_at) VALUES($1,$2,'revoke',$3)`, id, c.CustomerID, now)
	return err
}

func promotionDiscount(p *model.Promotion, eligible int64) int64 {
	if eligible < p.ThresholdAmount {
		return 0
	}
	var d int64
	switch p.Type {
	case model.PromotionDiscount:
		d = eligible * (10000 - p.DiscountValue) / 10000
	default:
		d = p.DiscountValue
	}
	if d > eligible {
		d = eligible
	}
	if d < 0 {
		d = 0
	}
	return d
}
func (s *pgxStore) ApplyCoupon(ctx context.Context, orderID, couponID, customerID int64, details []model.OrderDetail, now time.Time) (int64, error) {
	c, t, p, err := s.GetCoupon(ctx, couponID, true)
	if err != nil {
		return 0, err
	}
	if c.CustomerID != customerID {
		return 0, errs.FailedPrecondition("coupon does not belong to customer")
	}
	if c.Status != model.CouponAvailable {
		return 0, errs.Conflict("coupon is not available")
	}
	if !t.Enabled || t.ArchivedAt != nil || now.Before(t.StartsAt) || !now.Before(t.EndsAt) || !p.Enabled || p.ArchivedAt != nil || now.Before(p.StartsAt) || !now.Before(p.EndsAt) {
		return 0, errs.FailedPrecondition("coupon is outside its validity period")
	}
	products := map[int64]bool{}
	for _, id := range p.ProductIDs {
		products[id] = true
	}
	var eligible, gross int64
	for _, d := range details {
		gross += d.Subtotal
		if products[d.ProductID] {
			eligible += d.Subtotal
		}
	}
	discount := promotionDiscount(p, eligible)
	if discount <= 0 {
		return 0, errs.FailedPrecondition("coupon threshold is not met")
	}
	if discount > gross {
		discount = gross
	}
	snapshot, _ := json.Marshal(map[string]any{"type": p.Type, "threshold_amount": p.ThresholdAmount, "discount_value": p.DiscountValue, "starts_at": p.StartsAt, "ends_at": p.EndsAt, "product_ids": p.ProductIDs})
	if _, err := s.q.ExecContext(ctx, `UPDATE user_coupons SET status='locked',order_id=$1,locked_at=$2,updated_at=$2 WHERE id=$3 AND status='available'`, orderID, now, couponID); err != nil {
		return 0, err
	}
	if _, err := s.q.ExecContext(ctx, `INSERT INTO order_discounts(order_id,coupon_id,promotion_id,promotion_name,promotion_type,eligible_amount,discount_amount,rule_snapshot) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, orderID, couponID, p.ID, p.Name, p.Type, eligible, discount, snapshot); err != nil {
		return 0, err
	}
	if _, err := s.q.ExecContext(ctx, `UPDATE orders SET gross_amount=$1,discount_amount=$2,total_amount=$1-$2 WHERE id=$3`, gross, discount, orderID); err != nil {
		return 0, err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO coupon_usage_records(coupon_id,order_id,customer_id,action,discount_amount,created_at) VALUES($1,$2,$3,'lock',$4,$5)`, couponID, orderID, customerID, discount, now)
	return discount, err
}
func (s *pgxStore) ReleaseOrderCoupon(ctx context.Context, orderID int64, now time.Time) error {
	var couponID, customerID int64
	err := s.q.QueryRowContext(ctx, `UPDATE user_coupons SET status='available',order_id=NULL,locked_at=NULL,updated_at=$1 WHERE order_id=$2 AND status='locked' RETURNING id,customer_id`, now, orderID).Scan(&couponID, &customerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO coupon_usage_records(coupon_id,order_id,customer_id,action,created_at) VALUES($1,$2,$3,'release',$4)`, couponID, orderID, customerID, now)
	return err
}
func (s *pgxStore) FinalizeOrderCoupon(ctx context.Context, orderID int64, now time.Time) error {
	var couponID, customerID, discount int64
	err := s.q.QueryRowContext(ctx, `UPDATE user_coupons uc SET status='used',used_at=$1,updated_at=$1 FROM order_discounts od WHERE uc.id=od.coupon_id AND od.order_id=$2 AND uc.status='locked' RETURNING uc.id,uc.customer_id,od.discount_amount`, now, orderID).Scan(&couponID, &customerID, &discount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO coupon_usage_records(coupon_id,order_id,customer_id,action,discount_amount,created_at) VALUES($1,$2,$3,'use',$4,$5)`, couponID, orderID, customerID, discount, now)
	return err
}
func (s *pgxStore) GetOrderDiscount(ctx context.Context, orderID int64) (*model.OrderDiscount, error) {
	d := &model.OrderDiscount{}
	err := s.q.QueryRowContext(ctx, `SELECT id,order_id,coupon_id,promotion_id,promotion_name,promotion_type,eligible_amount,discount_amount,rule_snapshot::text,created_at FROM order_discounts WHERE order_id=$1`, orderID).Scan(&d.ID, &d.OrderID, &d.CouponID, &d.PromotionID, &d.PromotionName, &d.PromotionType, &d.EligibleAmount, &d.DiscountAmount, &d.RuleSnapshot, &d.CreatedAt)
	return d, notFoundOrErr(err)
}
func (s *pgxStore) ListCouponUsage(ctx context.Context, f CouponFilter) ([]model.CouponUsage, int, error) {
	where := ""
	args := []any{}
	if f.CustomerID != 0 {
		args = append(args, f.CustomerID)
		where = " WHERE customer_id=$1"
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM coupon_usage_records"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT id,coupon_id,COALESCE(order_id,0),customer_id,action,discount_amount,created_at FROM coupon_usage_records%s ORDER BY id DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.CouponUsage, error) {
		var u model.CouponUsage
		return u, r.Scan(&u.ID, &u.CouponID, &u.OrderID, &u.CustomerID, &u.Action, &u.DiscountAmount, &u.CreatedAt)
	})
	return items, total, err
}
func (s *pgxStore) StatsPromotions(ctx context.Context, limit int) ([]model.PromotionStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx, `SELECT p.id,p.name,count(*)::int,COALESCE(sum(od.discount_amount),0) FROM order_discounts od JOIN promotions p ON p.id=od.promotion_id JOIN orders o ON o.id=od.order_id WHERE o.process_status!='cancelled' GROUP BY p.id,p.name ORDER BY count(*) DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.PromotionStat, error) {
		var v model.PromotionStat
		return v, r.Scan(&v.PromotionID, &v.PromotionName, &v.UsageCount, &v.DiscountAmount)
	})
}
func (s *pgxStore) StatsPromotionProducts(ctx context.Context, limit int) ([]model.PromotionProductStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx, `SELECT d.product_id,max(d.product_name),sum(d.quantity)::int,COALESCE(sum(od.discount_amount*d.subtotal/NULLIF(od.eligible_amount,0)),0) FROM order_discounts od JOIN orders o ON o.id=od.order_id JOIN order_details d ON d.order_id=o.id JOIN promotion_products pp ON pp.promotion_id=od.promotion_id AND pp.product_id=d.product_id WHERE o.process_status!='cancelled' GROUP BY d.product_id ORDER BY sum(d.quantity) DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.PromotionProductStat, error) {
		var v model.PromotionProductStat
		return v, r.Scan(&v.ProductID, &v.ProductName, &v.UsageCount, &v.DiscountAmount)
	})
}
