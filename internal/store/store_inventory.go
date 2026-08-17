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

// store_inventory.go implements the flower-material inventory persistence:
// purchase batches (stock-in), product recipes, stock reservations, the
// immutable stock ledger and scrap records. Reservation/consume/release run
// inside the caller's transaction (see Service.ConfirmOrder etc.) and lock
// batch rows so concurrent confirms cannot oversell.

const batchCols = `b.id, b.flower_id, f.name, b.quantity, b.available, b.reserved, b.unit_cost,
	b.expiry_date, b.received_at, b.note, b.version, b.created_at, b.updated_at`

const batchFrom = "purchase_batches b JOIN flowers f ON f.id=b.flower_id"

func scanBatch(r scanner) (model.PurchaseBatch, error) {
	var b model.PurchaseBatch
	if err := r.Scan(&b.ID, &b.FlowerID, &b.FlowerName, &b.Quantity, &b.Available, &b.Reserved,
		&b.UnitCost, &b.ExpiryDate, &b.ReceivedAt, &b.Note, &b.Version, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return b, notFoundOrErr(err)
	}
	return b, nil
}

func (s *pgxStore) CreatePurchaseBatch(ctx context.Context, b *model.PurchaseBatch) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		err := tx.q.QueryRowContext(ctx,
			`INSERT INTO purchase_batches (flower_id, quantity, available, unit_cost, expiry_date, received_at, note)
			 VALUES ($1,$2,$2,$3,$4,$5,$6) RETURNING id, version, created_at, updated_at`,
			b.FlowerID, b.Quantity, b.UnitCost, b.ExpiryDate, b.ReceivedAt, b.Note).
			Scan(&b.ID, &b.Version, &b.CreatedAt, &b.UpdatedAt)
		if err != nil {
			return err
		}
		b.Available = b.Quantity
		b.Reserved = 0
		return tx.appendLedger(ctx, b.FlowerID, &b.ID, model.LedgerStockIn, b.Quantity, "batch", b.ID, "")
	})
}

func (s *pgxStore) GetPurchaseBatch(ctx context.Context, id int64) (*model.PurchaseBatch, error) {
	b, err := scanBatch(s.q.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE b.id=$1`, batchCols, batchFrom), id))
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *pgxStore) ListPurchaseBatches(ctx context.Context, f BatchFilter) ([]model.PurchaseBatch, int, error) {
	var conds []string
	var args []any
	add := func(c string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(c, len(args)))
	}
	addConst := func(c string) { conds = append(conds, c) }
	if f.FlowerID != 0 {
		add("b.flower_id=$%d", f.FlowerID)
	}
	switch strings.ToLower(f.Expired) {
	case "yes":
		addConst("b.expiry_date < current_date")
	case "no":
		addConst("b.expiry_date >= current_date")
	}
	if f.Search != "" {
		add("f.name ILIKE $%d", "%"+f.Search+"%")
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM purchase_batches b JOIN flowers f ON f.id=b.flower_id"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY b.expiry_date ASC, b.id DESC LIMIT $%d OFFSET $%d`, batchCols, batchFrom, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, func(r *sql.Rows) (model.PurchaseBatch, error) { return scanBatch(r) })
}

// ---------- recipes ----------

func (s *pgxStore) SetProductRecipe(ctx context.Context, productID int64, items []model.RecipeItem) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		if _, err := tx.q.ExecContext(ctx, "DELETE FROM product_recipes WHERE product_id=$1", productID); err != nil {
			return err
		}
		for i := range items {
			if _, err := tx.q.ExecContext(ctx,
				`INSERT INTO product_recipes (product_id, flower_id, quantity) VALUES ($1,$2,$3)`,
				productID, items[i].FlowerID, items[i].Quantity); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *pgxStore) GetProductRecipe(ctx context.Context, productID int64) ([]model.RecipeItem, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT r.id, r.product_id, r.flower_id, f.name, r.quantity
		 FROM product_recipes r JOIN flowers f ON f.id=r.flower_id
		 WHERE r.product_id=$1 ORDER BY r.id`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.RecipeItem, error) {
		var it model.RecipeItem
		return it, r.Scan(&it.ID, &it.ProductID, &it.FlowerID, &it.FlowerName, &it.Quantity)
	})
}

// ---------- reservations ----------

type reservationRow struct {
	id, batch, flower int64
	qty               int
}

func (s *pgxStore) ReserveFlowers(ctx context.Context, orderID, taskID int64, reqs []FlowerRequirement) error {
	for _, req := range reqs {
		if req.Quantity <= 0 {
			continue
		}
		rows, err := s.q.QueryContext(ctx,
			`SELECT b.id, b.available, b.expiry_date FROM purchase_batches b
			 WHERE b.flower_id=$1 AND b.available>0 AND b.expiry_date >= current_date
			 ORDER BY b.expiry_date ASC, b.id ASC FOR UPDATE`, req.FlowerID)
		if err != nil {
			return err
		}
		var batches []fefoBatch
		for rows.Next() {
			var fb fefoBatch
			if err := rows.Scan(&fb.id, &fb.available, &fb.expiry); err != nil {
				rows.Close()
				return err
			}
			batches = append(batches, fb)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		allocs, err := allocateFEFO(batches, req.Quantity)
		if err != nil {
			return errs.FailedPrecondition(fmt.Sprintf("insufficient available stock for flower %d", req.FlowerID))
		}
		for _, a := range allocs {
			res, err := s.q.ExecContext(ctx,
				`UPDATE purchase_batches SET available=available-$1, reserved=reserved+$1, updated_at=now()
				 WHERE id=$2 AND available>=$1`, a.qty, a.id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return errs.Conflict("batch stock changed concurrently")
			}
			if err := s.q.QueryRowContext(ctx,
				`INSERT INTO stock_reservations (flower_id, batch_id, order_id, task_id, quantity)
				 VALUES ($1,$2,$3,$4,$5) RETURNING id`,
				req.FlowerID, a.id, orderID, taskID, a.qty).Scan(new(int64)); err != nil {
				return err
			}
			if err := s.appendLedger(ctx, req.FlowerID, &a.id, model.LedgerReserve, a.qty, "task", taskID, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *pgxStore) ConsumeReservations(ctx context.Context, taskID int64) error {
	items, err := s.activeReservations(ctx, "task_id", taskID)
	if err != nil {
		return err
	}
	for _, r := range items {
		// Lock the batch row and enforce the business constraint that expired
		// batches may only be scrapped, never consumed. A reservation made
		// against a batch that has since expired must not be drawn down here.
		var expired bool
		if err := s.q.QueryRowContext(ctx,
			`SELECT expiry_date < current_date FROM purchase_batches WHERE id=$1 FOR UPDATE`, r.batch).
			Scan(&expired); err != nil {
			return notFoundOrErr(err)
		}
		if expired {
			return errs.FailedPrecondition(fmt.Sprintf("batch %d has expired; expired batches must be scrapped", r.batch))
		}
		res, err := s.q.ExecContext(ctx,
			`UPDATE purchase_batches SET reserved=reserved-$1, updated_at=now()
			 WHERE id=$2 AND reserved>=$1`, r.qty, r.batch)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errs.Conflict(fmt.Sprintf("batch %d has no reserved stock to consume", r.batch))
		}
		// Finalize the reservation only if it is still active. If the reserved
		// stock was released concurrently this matches no row; the batch
		// decrement above is then rolled back by the enclosing transaction.
		res2, err := s.q.ExecContext(ctx,
			`UPDATE stock_reservations SET status='consumed' WHERE id=$1 AND status='active'`, r.id)
		if err != nil {
			return err
		}
		if n, _ := res2.RowsAffected(); n == 0 {
			return errs.Conflict(fmt.Sprintf("reservation %d is no longer active", r.id))
		}
		if err := s.appendLedger(ctx, r.flower, &r.batch, model.LedgerConsume, r.qty, "task", taskID, ""); err != nil {
			return err
		}
	}
	return nil
}

func (s *pgxStore) ReleaseReservations(ctx context.Context, orderID int64) error {
	items, err := s.activeReservations(ctx, "order_id", orderID)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, r := range items {
		// Move the reserved stock back to available only while the batch still
		// holds it. When the material was consumed concurrently the guarded
		// update matches no row; skipping it (and its ledger entry) keeps the
		// ledger consistent with the batch balances instead of recording a
		// phantom release for stock that is already gone.
		res, err := s.q.ExecContext(ctx,
			`UPDATE purchase_batches SET available=available+$1, reserved=reserved-$1, updated_at=now()
			 WHERE id=$2 AND reserved>=$1`, r.qty, r.batch)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		// Finalize the reservation only if it is still active. If it was
		// consumed concurrently this matches no row; returning the error rolls
		// the whole transaction (and the batch change above) back so the batch
		// balances stay correct.
		res2, err := s.q.ExecContext(ctx,
			`UPDATE stock_reservations SET status='released', released_at=$2 WHERE id=$1 AND status='active'`,
			r.id, now)
		if err != nil {
			return err
		}
		if n, _ := res2.RowsAffected(); n == 0 {
			return errs.Conflict(fmt.Sprintf("reservation %d is no longer active", r.id))
		}
		if err := s.appendLedger(ctx, r.flower, &r.batch, model.LedgerRelease, r.qty, "order", orderID, ""); err != nil {
			return err
		}
	}
	return nil
}

func (s *pgxStore) activeReservations(ctx context.Context, col string, id int64) ([]reservationRow, error) {
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT id, batch_id, flower_id, quantity FROM stock_reservations
		 WHERE %s=$1 AND status='active' ORDER BY id`, col), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []reservationRow
	for rows.Next() {
		var r reservationRow
		if err := rows.Scan(&r.id, &r.batch, &r.flower, &r.qty); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

// ---------- stock queries ----------

func (s *pgxStore) GetFlowerStock(ctx context.Context, flowerID int64) (*model.FlowerStock, error) {
	row := s.q.QueryRowContext(ctx,
		`SELECT f.id, f.name, f.unit,
		 COALESCE(SUM(b.available),0), COALESCE(SUM(b.reserved),0), COUNT(b.id)
		 FROM flowers f LEFT JOIN purchase_batches b ON b.flower_id=f.id
		 WHERE f.id=$1 GROUP BY f.id`, flowerID)
	var st model.FlowerStock
	if err := row.Scan(&st.FlowerID, &st.FlowerName, &st.Unit, &st.Available, &st.Reserved, &st.BatchCount); err != nil {
		return nil, notFoundOrErr(err)
	}
	st.OnHand = st.Available + st.Reserved
	return &st, nil
}

func (s *pgxStore) ListFlowerStock(ctx context.Context, threshold int) ([]model.FlowerStock, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT f.id, f.name, f.unit,
		 COALESCE(SUM(b.available),0), COALESCE(SUM(b.reserved),0), COUNT(b.id)
		 FROM flowers f LEFT JOIN purchase_batches b ON b.flower_id=f.id
		 WHERE f.archived_at IS NULL
		 GROUP BY f.id, f.name, f.unit ORDER BY f.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.FlowerStock, error) {
		var st model.FlowerStock
		if err := r.Scan(&st.FlowerID, &st.FlowerName, &st.Unit, &st.Available, &st.Reserved, &st.BatchCount); err != nil {
			return st, err
		}
		st.OnHand = st.Available + st.Reserved
		st.IsLow = st.Available <= threshold
		return st, nil
	})
}

func (s *pgxStore) ListNearExpiryBatches(ctx context.Context, days int) ([]model.NearExpiryBatch, error) {
	if days < 0 {
		days = 0
	}
	rows, err := s.q.QueryContext(ctx,
		`SELECT b.id, b.flower_id, f.name, b.quantity, b.available, b.reserved, b.unit_cost,
		 b.expiry_date, b.received_at, b.note, b.version, b.created_at, b.updated_at,
		 (b.expiry_date - current_date)
		 FROM purchase_batches b JOIN flowers f ON f.id=b.flower_id
		 WHERE b.available>0 AND b.expiry_date >= current_date AND b.expiry_date <= (current_date + $1::int)
		 ORDER BY b.expiry_date ASC, b.id ASC`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.NearExpiryBatch, error) {
		var n model.NearExpiryBatch
		if err := r.Scan(&n.ID, &n.FlowerID, &n.FlowerName, &n.Quantity, &n.Available, &n.Reserved,
			&n.UnitCost, &n.ExpiryDate, &n.ReceivedAt, &n.Note, &n.Version, &n.CreatedAt, &n.UpdatedAt,
			&n.DaysToExpiry); err != nil {
			return n, err
		}
		return n, nil
	})
}

// ---------- scrap ----------

func (s *pgxStore) CreateScrap(ctx context.Context, sc *model.Scrap) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		var flowerID int64
		var available int
		err := tx.q.QueryRowContext(ctx,
			`SELECT flower_id, available FROM purchase_batches WHERE id=$1 FOR UPDATE`, sc.BatchID).
			Scan(&flowerID, &available)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NotFound("purchase batch not found")
		}
		if err != nil {
			return err
		}
		if sc.Quantity > available {
			return errs.FailedPrecondition("insufficient available stock to scrap")
		}
		if _, err := tx.q.ExecContext(ctx,
			`UPDATE purchase_batches SET available=available-$1, updated_at=now() WHERE id=$2`,
			sc.Quantity, sc.BatchID); err != nil {
			return err
		}
		sc.FlowerID = flowerID
		if err := tx.q.QueryRowContext(ctx,
			`INSERT INTO scrap_records (flower_id, batch_id, quantity, reason, operator)
			 VALUES ($1,$2,$3,$4,$5) RETURNING id, created_at`,
			flowerID, sc.BatchID, sc.Quantity, sc.Reason, sc.Operator).Scan(&sc.ID, &sc.CreatedAt); err != nil {
			return err
		}
		var name string
		if err := tx.q.QueryRowContext(ctx, "SELECT name FROM flowers WHERE id=$1", flowerID).Scan(&name); err != nil {
			return notFoundOrErr(err)
		}
		sc.FlowerName = name
		return tx.appendLedger(ctx, flowerID, &sc.BatchID, model.LedgerScrap, sc.Quantity, "scrap", sc.ID, sc.Reason)
	})
}

func (s *pgxStore) ListScraps(ctx context.Context, f ScrapFilter) ([]model.Scrap, int, error) {
	var conds []string
	var args []any
	add := func(c string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(c, len(args)))
	}
	if f.FlowerID != 0 {
		add("s.flower_id=$%d", f.FlowerID)
	}
	if f.BatchID != 0 {
		add("s.batch_id=$%d", f.BatchID)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM scrap_records s"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT s.id, s.flower_id, f.name, s.batch_id, s.quantity, s.reason, s.operator, s.created_at
		 FROM scrap_records s JOIN flowers f ON f.id=s.flower_id%s ORDER BY s.id DESC LIMIT $%d OFFSET $%d`,
			where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, func(r *sql.Rows) (model.Scrap, error) {
		var sc model.Scrap
		return sc, r.Scan(&sc.ID, &sc.FlowerID, &sc.FlowerName, &sc.BatchID, &sc.Quantity, &sc.Reason, &sc.Operator, &sc.CreatedAt)
	})
}

// ---------- ledger ----------

func (s *pgxStore) ListLedger(ctx context.Context, f LedgerFilter) ([]model.StockLedger, int, error) {
	var conds []string
	var args []any
	add := func(c string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(c, len(args)))
	}
	if f.FlowerID != 0 {
		add("l.flower_id=$%d", f.FlowerID)
	}
	if f.BatchID != 0 {
		add("l.batch_id=$%d", f.BatchID)
	}
	if f.Type != "" {
		add("l.type=$%d", f.Type)
	}
	if f.RefType != "" {
		add("l.ref_type=$%d", f.RefType)
	}
	if f.RefID != 0 {
		add("l.ref_id=$%d", f.RefID)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM stock_ledger l"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT l.id, l.flower_id, f.name, l.batch_id, l.type, l.quantity, l.ref_type, l.ref_id, l.note, l.created_at
		 FROM stock_ledger l LEFT JOIN flowers f ON f.id=l.flower_id%s ORDER BY l.id DESC LIMIT $%d OFFSET $%d`,
			where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, func(r *sql.Rows) (model.StockLedger, error) {
		var l model.StockLedger
		var batchID sql.NullInt64
		var flowerName sql.NullString
		if err := r.Scan(&l.ID, &l.FlowerID, &flowerName, &batchID, &l.Type, &l.Quantity, &l.RefType, &l.RefID, &l.Note, &l.CreatedAt); err != nil {
			return l, err
		}
		l.BatchID = ptrInt64(batchID)
		l.FlowerName = flowerName.String
		return l, nil
	})
}

// ---------- helpers ----------

type fefoBatch struct {
	id        int64
	available int
	expiry    time.Time
}

type batchAlloc struct {
	id  int64
	qty int
}

// allocateFEFO distributes required units across batches that the caller has
// already filtered (non-expired) and sorted by expiry then id. The last batch
// is partially consumed when needed. Returns a FailedPrecondition error when
// the combined available stock cannot satisfy the demand.
func allocateFEFO(batches []fefoBatch, required int) ([]batchAlloc, error) {
	if required <= 0 {
		return nil, nil
	}
	var total int
	for _, b := range batches {
		total += b.available
	}
	if total < required {
		return nil, errs.FailedPrecondition("insufficient available stock")
	}
	allocs := make([]batchAlloc, 0, len(batches))
	need := required
	for _, b := range batches {
		if need <= 0 {
			break
		}
		take := b.available
		if take > need {
			take = need
		}
		if take > 0 {
			allocs = append(allocs, batchAlloc{id: b.id, qty: take})
			need -= take
		}
	}
	if need > 0 {
		return nil, errs.FailedPrecondition("insufficient available stock")
	}
	return allocs, nil
}

// appendLedger writes one immutable movement row. batchID may be nil.
func (s *pgxStore) appendLedger(ctx context.Context, flowerID int64, batchID *int64, typ string, qty int, refType string, refID int64, note string) error {
	_, err := s.q.ExecContext(ctx,
		`INSERT INTO stock_ledger (flower_id, batch_id, type, quantity, ref_type, ref_id, note)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		flowerID, nullInt(batchID), typ, qty, refType, refID, note)
	return err
}
