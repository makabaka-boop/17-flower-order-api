package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

// ---------------- couriers ----------------

func scanCourier(r scanner) (model.Courier, error) {
	var c model.Courier
	var ar sql.NullTime
	if err := r.Scan(&c.ID, &c.Name, &c.Phone, &c.Enabled, &ar, &c.Version, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return c, notFoundOrErr(err)
	}
	c.ArchivedAt = ptrTime(ar)
	return c, nil
}

const courierCols = "id, name, phone, enabled, archived_at, version, created_at, updated_at"

func (s *pgxStore) CreateCourier(ctx context.Context, c *model.Courier) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO delivery_couriers (name, phone, enabled) VALUES ($1,$2,$3)
		 RETURNING id, version, created_at, updated_at`,
		c.Name, c.Phone, c.Enabled).Scan(&c.ID, &c.Version, &c.CreatedAt, &c.UpdatedAt))
}

func (s *pgxStore) GetCourier(ctx context.Context, id int64) (*model.Courier, error) {
	c, err := scanCourier(s.q.QueryRowContext(ctx, `SELECT `+courierCols+` FROM delivery_couriers WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *pgxStore) UpdateCourier(ctx context.Context, c *model.Courier) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE delivery_couriers SET name=$1, phone=$2, enabled=$3, version=version+1, updated_at=now()
		 WHERE id=$4 AND version=$5 AND archived_at IS NULL RETURNING version, updated_at`,
		c.Name, c.Phone, c.Enabled, c.ID, c.Version).Scan(&c.Version, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s.versionErr(ctx, "delivery_couriers", c.ID, c.Version)
	}
	return err
}

func (s *pgxStore) ArchiveCourier(ctx context.Context, id int64, now time.Time) error {
	return s.archive(ctx, "delivery_couriers", id, now)
}

func (s *pgxStore) ListCouriers(ctx context.Context, f PageFilter) ([]model.Courier, int, error) {
	return listPage(ctx, s.q, "delivery_couriers", courierCols, "id", "name,phone", f,
		func(r *sql.Rows) (model.Courier, error) { return scanCourier(r) })
}

// ---------------- zones ----------------

func scanZone(r scanner) (model.DeliveryZone, error) {
	var z model.DeliveryZone
	var ar sql.NullTime
	if err := r.Scan(&z.ID, &z.Name, &z.Keywords, &z.Description, &ar, &z.Version, &z.CreatedAt, &z.UpdatedAt); err != nil {
		return z, notFoundOrErr(err)
	}
	z.ArchivedAt = ptrTime(ar)
	return z, nil
}

const zoneCols = "id, name, keywords, description, archived_at, version, created_at, updated_at"

func (s *pgxStore) CreateZone(ctx context.Context, z *model.DeliveryZone) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO delivery_zones (name, keywords, description) VALUES ($1,$2,$3)
		 RETURNING id, version, created_at, updated_at`,
		z.Name, z.Keywords, z.Description).Scan(&z.ID, &z.Version, &z.CreatedAt, &z.UpdatedAt))
}

func (s *pgxStore) GetZone(ctx context.Context, id int64) (*model.DeliveryZone, error) {
	z, err := scanZone(s.q.QueryRowContext(ctx, `SELECT `+zoneCols+` FROM delivery_zones WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &z, nil
}

func (s *pgxStore) UpdateZone(ctx context.Context, z *model.DeliveryZone) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE delivery_zones SET name=$1, keywords=$2, description=$3, version=version+1, updated_at=now()
		 WHERE id=$4 AND version=$5 AND archived_at IS NULL RETURNING version, updated_at`,
		z.Name, z.Keywords, z.Description, z.ID, z.Version).Scan(&z.Version, &z.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s.versionErr(ctx, "delivery_zones", z.ID, z.Version)
	}
	return err
}

func (s *pgxStore) ArchiveZone(ctx context.Context, id int64, now time.Time) error {
	return s.archive(ctx, "delivery_zones", id, now)
}

func (s *pgxStore) ListZones(ctx context.Context, f PageFilter) ([]model.DeliveryZone, int, error) {
	return listPage(ctx, s.q, "delivery_zones", zoneCols, "id", "name", f,
		func(r *sql.Rows) (model.DeliveryZone, error) { return scanZone(r) })
}

func (s *pgxStore) GetZonesByIDs(ctx context.Context, ids []int64) (map[int64]*model.DeliveryZone, error) {
	m := make(map[int64]*model.DeliveryZone, len(ids))
	if len(ids) == 0 {
		return m, nil
	}
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM delivery_zones WHERE id = ANY($1)`, zoneCols), ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		z, err := scanZone(rows)
		if err != nil {
			return nil, err
		}
		pp := z
		m[z.ID] = &pp
	}
	return m, rows.Err()
}

// ---------------- courier<->zone mapping ----------------

func (s *pgxStore) SetCourierZones(ctx context.Context, courierID int64, zoneIDs []int64) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		if _, err := tx.q.ExecContext(ctx, "DELETE FROM courier_zones WHERE courier_id=$1", courierID); err != nil {
			return err
		}
		for _, zid := range zoneIDs {
			if _, err := tx.q.ExecContext(ctx,
				`INSERT INTO courier_zones (courier_id, zone_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
				courierID, zid); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *pgxStore) GetCourierZones(ctx context.Context, courierID int64) ([]model.DeliveryZone, error) {
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM delivery_zones z JOIN courier_zones cz ON cz.zone_id=z.id WHERE cz.courier_id=$1 ORDER BY z.id`, zoneCols), courierID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.DeliveryZone, error) { return scanZone(r) })
}

// ---------------- delivery orders ----------------

func (s *pgxStore) NextDeliveryNumber(ctx context.Context, now time.Time) (string, error) {
	var seq int64
	if err := s.q.QueryRowContext(ctx, "SELECT nextval('delivery_number_seq')").Scan(&seq); err != nil {
		return "", err
	}
	return fmt.Sprintf("DP%s-%06d", now.UTC().Format("20060102"), seq), nil
}

const deliverySelectCols = `d.id, d.number, d.order_id, o.number, d.courier_id, d.courier_name,
	d.zone_id, d.zone_name, d.address, d.status, d.estimated_at, d.departed_at, d.delivered_at,
	d.recipient, d.signed_at, d.voucher_url, d.fail_reason, d.note, d.version, d.created_at, d.updated_at`

const deliveryFrom = "delivery_orders d JOIN orders o ON o.id=d.order_id"

func scanDelivery(r scanner) (*model.DeliveryOrder, error) {
	d := &model.DeliveryOrder{}
	var zoneID sql.NullInt64
	var estimatedAt, departedAt, deliveredAt, signedAt sql.NullTime
	err := r.Scan(&d.ID, &d.Number, &d.OrderID, &d.OrderNumber, &d.CourierID, &d.CourierName,
		&zoneID, &d.ZoneName, &d.Address, &d.Status, &estimatedAt, &departedAt, &deliveredAt,
		&d.Recipient, &signedAt, &d.VoucherURL, &d.FailReason, &d.Note, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, notFoundOrErr(err)
	}
	d.ZoneID = ptrInt64(zoneID)
	d.EstimatedAt = ptrTime(estimatedAt)
	d.DepartedAt = ptrTime(departedAt)
	d.DeliveredAt = ptrTime(deliveredAt)
	d.SignedAt = ptrTime(signedAt)
	return d, nil
}

func (s *pgxStore) queryDeliveries(ctx context.Context, query string, args ...any) ([]model.DeliveryOrder, error) {
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.DeliveryOrder, error) {
		d, err := scanDelivery(r)
		if err != nil {
			return model.DeliveryOrder{}, err
		}
		return *d, nil
	})
}

// CreateDelivery inserts a delivery order and its first trajectory entry inside
// a single transaction. The partial unique index uniq_delivery_active rejects a
// second active row for the same order; we translate the PK violation into a
// Conflict so callers get a stable error code.
func (s *pgxStore) CreateDelivery(ctx context.Context, d *model.DeliveryOrder, track *model.DeliveryTrack) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		err := tx.q.QueryRowContext(ctx,
			`INSERT INTO delivery_orders (number, order_id, courier_id, courier_name, zone_id, zone_name,
			     address, status, estimated_at, note)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id, version, created_at, updated_at`,
			d.Number, d.OrderID, d.CourierID, d.CourierName, nullInt(d.ZoneID), d.ZoneName,
			d.Address, d.Status, nullTime(d.EstimatedAt), d.Note).
			Scan(&d.ID, &d.Version, &d.CreatedAt, &d.UpdatedAt)
		if err != nil {
			return translateDeliveryConflict(err)
		}
		track.DeliveryID = d.ID
		track.CreatedAt = d.CreatedAt
		return tx.CreateDeliveryTrack(ctx, track)
	})
}

func (s *pgxStore) GetDelivery(ctx context.Context, id int64) (*model.DeliveryOrder, error) {
	return scanDelivery(s.q.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE d.id=$1`, deliverySelectCols, deliveryFrom), id))
}

func (s *pgxStore) GetActiveDeliveryByOrder(ctx context.Context, orderID int64) (*model.DeliveryOrder, error) {
	return scanDelivery(s.q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s WHERE d.order_id=$1 AND d.status IN ('assigned','departed') ORDER BY d.id DESC LIMIT 1`, deliverySelectCols, deliveryFrom), orderID))
}

func (s *pgxStore) GetLatestDeliveryByOrder(ctx context.Context, orderID int64) (*model.DeliveryOrder, error) {
	return scanDelivery(s.q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s WHERE d.order_id=$1 ORDER BY d.id DESC LIMIT 1`, deliverySelectCols, deliveryFrom), orderID))
}

func (s *pgxStore) ListDeliveries(ctx context.Context, f DeliveryFilter) ([]model.DeliveryOrder, int, error) {
	var conds []string
	var args []any
	add := func(cond string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.OrderID != 0 {
		add("d.order_id=$%d", f.OrderID)
	}
	if f.Courier != 0 {
		add("d.courier_id=$%d", f.Courier)
	}
	if f.Status != "" {
		add("d.status=$%d", f.Status)
	}
	if f.ZoneID != 0 {
		add("d.zone_id=$%d", f.ZoneID)
	}
	// current_date / now() are SQL functions, not bind values, so they are
	// inlined into the predicate. Passing them as parameters made PostgreSQL
	// try to coerce the text literal "current_date"/"now()" to a date /
	// timestamptz, failing with "invalid input syntax for type date".
	if f.Today {
		conds = append(conds, "o.delivery_at::date = current_date")
	}
	if f.Overdue {
		conds = append(conds, "d.status IN ('assigned','departed') AND d.estimated_at IS NOT NULL AND d.estimated_at < now()")
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM delivery_orders d JOIN orders o ON o.id=d.order_id"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY d.id DESC LIMIT $%d OFFSET $%d`, deliverySelectCols, deliveryFrom, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, func(r *sql.Rows) (model.DeliveryOrder, error) {
		d, err := scanDelivery(r)
		if err != nil {
			return model.DeliveryOrder{}, err
		}
		return *d, nil
	})
}

// UpdateDeliveryCourier reassigns an assigned (not-yet-departed) delivery
// order in place. Because the courier change may also move the order into a
// different service zone and carry a fresh estimate / note, the full snapshot
// is refreshed: courier, zone, address, estimated_at and note. Guarded by
// status='assigned' for race safety.
func (s *pgxStore) UpdateDeliveryCourier(ctx context.Context, d *model.DeliveryOrder, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE delivery_orders SET courier_id=$1, courier_name=$2, zone_id=$3, zone_name=$4,
		     address=$5, estimated_at=$6, note=$7, updated_at=$8
		 WHERE id=$9 AND status='assigned'`,
		d.CourierID, d.CourierName, nullInt(d.ZoneID), d.ZoneName, d.Address,
		nullTime(d.EstimatedAt), d.Note, now, d.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.deliveryConflict(ctx, d.ID, "only assigned deliveries can be reassigned in place")
	}
	return nil
}

func (s *pgxStore) DepartDelivery(ctx context.Context, id int64, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE delivery_orders SET status='departed', departed_at=$1, updated_at=$1
		 WHERE id=$2 AND status='assigned'`, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.deliveryConflict(ctx, id, "delivery is not in the assigned status")
	}
	return nil
}

func (s *pgxStore) DeliverDelivery(ctx context.Context, id int64, recipient, voucherURL string, signedAt, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE delivery_orders SET status='delivered', delivered_at=$1, signed_at=$2, recipient=$3, voucher_url=$4, updated_at=$1
		 WHERE id=$5 AND status='departed'`, now, signedAt, recipient, voucherURL, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.deliveryConflict(ctx, id, "delivery is not in the departed status")
	}
	return nil
}

func (s *pgxStore) FailDelivery(ctx context.Context, id int64, reason string, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE delivery_orders SET status='failed', fail_reason=$1, updated_at=$2
		 WHERE id=$3 AND status IN ('assigned','departed')`, reason, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.deliveryConflict(ctx, id, "delivery cannot be failed in its current status")
	}
	return nil
}

// SetOrderTasksCompleted advances every pending_delivery task of an order to
// completed in a single guarded statement, returning the number moved. The
// caller verifies this matches the task count to detect races.
func (s *pgxStore) SetOrderTasksCompleted(ctx context.Context, orderID int64, now time.Time) (int, error) {
	res, err := s.q.ExecContext(ctx,
		`UPDATE production_tasks SET status='completed', completed_at=$1, updated_at=$1
		 WHERE order_id=$2 AND status='pending_delivery'`, now, orderID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *pgxStore) deliveryConflict(ctx context.Context, id int64, msg string) error {
	var did int64
	err := s.q.QueryRowContext(ctx, "SELECT id FROM delivery_orders WHERE id=$1", id).Scan(&did)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.NotFound("delivery not found")
	}
	if err != nil {
		return err
	}
	return errs.Conflict(msg)
}

// translateDeliveryConflict maps a unique-violation on the active-row partial
// index into a Conflict so the service layer returns a stable error code.
func translateDeliveryConflict(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "uniq_delivery_active") {
		return errs.Conflict("an active delivery already exists for this order")
	}
	return err
}

// ---------------- delivery tracks ----------------

func scanTrack(r scanner) (model.DeliveryTrack, error) {
	t := model.DeliveryTrack{}
	var courierID sql.NullInt64
	if err := r.Scan(&t.ID, &t.DeliveryID, &t.Action, &t.FromStatus, &t.ToStatus, &courierID, &t.CourierName, &t.Reason, &t.Note, &t.Operator, &t.CreatedAt); err != nil {
		return t, notFoundOrErr(err)
	}
	t.CourierID = ptrInt64(courierID)
	return t, nil
}

func (s *pgxStore) CreateDeliveryTrack(ctx context.Context, t *model.DeliveryTrack) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO delivery_tracks (delivery_id, action, from_status, to_status, courier_id, courier_name, reason, note, operator, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		t.DeliveryID, t.Action, t.FromStatus, t.ToStatus, nullInt(t.CourierID), t.CourierName, t.Reason, t.Note, t.Operator, t.CreatedAt).Scan(&t.ID))
}

func (s *pgxStore) ListDeliveryTracks(ctx context.Context, deliveryID int64) ([]model.DeliveryTrack, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT id, delivery_id, action, from_status, to_status, courier_id, courier_name, reason, note, operator, created_at
		 FROM delivery_tracks WHERE delivery_id=$1 ORDER BY id`, deliveryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.DeliveryTrack, error) { return scanTrack(r) })
}

// ---------------- delivery stats ----------------

func (s *pgxStore) StatsTodayDeliveries(ctx context.Context) ([]model.DeliveryOrder, error) {
	return s.queryDeliveries(ctx, fmt.Sprintf(
		`SELECT %s FROM %s WHERE d.status IN ('assigned','departed') AND o.delivery_at::date = current_date
		 ORDER BY o.delivery_at, d.id`, deliverySelectCols, deliveryFrom))
}

func (s *pgxStore) StatsOverdueDeliveries(ctx context.Context) ([]model.DeliveryOrder, error) {
	return s.queryDeliveries(ctx, fmt.Sprintf(
		`SELECT %s FROM %s WHERE d.status IN ('assigned','departed') AND d.estimated_at IS NOT NULL AND d.estimated_at < now()
		 ORDER BY d.estimated_at, d.id`, deliverySelectCols, deliveryFrom))
}

func (s *pgxStore) StatsCourierCompletions(ctx context.Context) ([]model.CourierStat, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT c.id, c.name,
		 COUNT(d.id) FILTER (WHERE d.status='delivered'),
		 COUNT(d.id) FILTER (WHERE d.status='delivered' AND d.delivered_at::date = current_date)
		 FROM delivery_couriers c
		 LEFT JOIN delivery_orders d ON d.courier_id=c.id AND d.status='delivered'
		 WHERE c.archived_at IS NULL
		 GROUP BY c.id, c.name
		 ORDER BY COUNT(d.id) FILTER (WHERE d.status='delivered') DESC, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.CourierStat, error) {
		var st model.CourierStat
		return st, r.Scan(&st.CourierID, &st.CourierName, &st.TotalDelivered, &st.TodayDelivered)
	})
}
