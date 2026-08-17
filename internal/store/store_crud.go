package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"flower-order-api/internal/model"
)

func scanCustomer(r scanner) (model.Customer, error) {
	var c model.Customer
	var ar sql.NullTime
	if err := r.Scan(&c.ID, &c.Name, &c.Phone, &c.Address, &c.Note, &ar, &c.Version, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return c, notFoundOrErr(err)
	}
	c.ArchivedAt = ptrTime(ar)
	return c, nil
}

const customerCols = "id, name, phone, address, note, archived_at, version, created_at, updated_at"

func (s *pgxStore) CreateCustomer(ctx context.Context, c *model.Customer) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO customers (name, phone, address, note) VALUES ($1,$2,$3,$4)
		 RETURNING id, version, created_at, updated_at`,
		c.Name, c.Phone, c.Address, c.Note).Scan(&c.ID, &c.Version, &c.CreatedAt, &c.UpdatedAt))
}

func (s *pgxStore) GetCustomer(ctx context.Context, id int64) (*model.Customer, error) {
	c, err := scanCustomer(s.q.QueryRowContext(ctx, `SELECT `+customerCols+` FROM customers WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *pgxStore) UpdateCustomer(ctx context.Context, c *model.Customer) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE customers SET name=$1, phone=$2, address=$3, note=$4, version=version+1, updated_at=now()
		 WHERE id=$5 AND version=$6 AND archived_at IS NULL RETURNING version, updated_at`,
		c.Name, c.Phone, c.Address, c.Note, c.ID, c.Version).Scan(&c.Version, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s.versionErr(ctx, "customers", c.ID, c.Version)
	}
	return err
}

func (s *pgxStore) ArchiveCustomer(ctx context.Context, id int64, now time.Time) error {
	return s.archive(ctx, "customers", id, now)
}

func (s *pgxStore) ListCustomers(ctx context.Context, f PageFilter) ([]model.Customer, int, error) {
	return listPage(ctx, s.q, "customers", customerCols, "id", "name,phone", f,
		func(r *sql.Rows) (model.Customer, error) { return scanCustomer(r) })
}

func scanFlower(r scanner) (model.Flower, error) {
	var f model.Flower
	var ar sql.NullTime
	if err := r.Scan(&f.ID, &f.Name, &f.Color, &f.Season, &f.Unit, &ar, &f.Version, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return f, notFoundOrErr(err)
	}
	f.ArchivedAt = ptrTime(ar)
	return f, nil
}

const flowerCols = "id, name, color, season, unit, archived_at, version, created_at, updated_at"

func (s *pgxStore) CreateFlower(ctx context.Context, f *model.Flower) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO flowers (name, color, season, unit) VALUES ($1,$2,$3,$4)
		 RETURNING id, version, created_at, updated_at`,
		f.Name, f.Color, f.Season, f.Unit).Scan(&f.ID, &f.Version, &f.CreatedAt, &f.UpdatedAt))
}

func (s *pgxStore) GetFlower(ctx context.Context, id int64) (*model.Flower, error) {
	f, err := scanFlower(s.q.QueryRowContext(ctx, `SELECT `+flowerCols+` FROM flowers WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *pgxStore) UpdateFlower(ctx context.Context, f *model.Flower) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE flowers SET name=$1, color=$2, season=$3, unit=$4, version=version+1, updated_at=now()
		 WHERE id=$5 AND version=$6 AND archived_at IS NULL RETURNING version, updated_at`,
		f.Name, f.Color, f.Season, f.Unit, f.ID, f.Version).Scan(&f.Version, &f.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s.versionErr(ctx, "flowers", f.ID, f.Version)
	}
	return err
}

func (s *pgxStore) ArchiveFlower(ctx context.Context, id int64, now time.Time) error {
	return s.archive(ctx, "flowers", id, now)
}

func (s *pgxStore) ListFlowers(ctx context.Context, f PageFilter) ([]model.Flower, int, error) {
	return listPage(ctx, s.q, "flowers", flowerCols, "id", "name", f,
		func(r *sql.Rows) (model.Flower, error) { return scanFlower(r) })
}

func scanProduct(r scanner) (model.Product, error) {
	var p model.Product
	var ar sql.NullTime
	if err := r.Scan(&p.ID, &p.Name, &p.FlowerID, &p.FlowerName, &p.Price, &p.Status, &p.Description, &ar, &p.Version, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return p, notFoundOrErr(err)
	}
	p.ArchivedAt = ptrTime(ar)
	return p, nil
}

const productFrom = "products p JOIN flowers f ON f.id=p.flower_id"
const productCols = "p.id, p.name, p.flower_id, f.name, p.price, p.status, p.description, p.archived_at, p.version, p.created_at, p.updated_at"

func (s *pgxStore) CreateProduct(ctx context.Context, p *model.Product) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO products (name, flower_id, price, status, description) VALUES ($1,$2,$3,$4,$5)
		 RETURNING id, version, created_at, updated_at`,
		p.Name, p.FlowerID, p.Price, p.Status, p.Description).Scan(&p.ID, &p.Version, &p.CreatedAt, &p.UpdatedAt))
}

func (s *pgxStore) GetProduct(ctx context.Context, id int64) (*model.Product, error) {
	p, err := scanProduct(s.q.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE p.id=$1`, productCols, productFrom), id))
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *pgxStore) UpdateProduct(ctx context.Context, p *model.Product) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE products SET name=$1, flower_id=$2, price=$3, status=$4, description=$5, version=version+1, updated_at=now()
		 WHERE id=$6 AND version=$7 AND archived_at IS NULL RETURNING version, updated_at`,
		p.Name, p.FlowerID, p.Price, p.Status, p.Description, p.ID, p.Version).Scan(&p.Version, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s.versionErr(ctx, "products", p.ID, p.Version)
	}
	return err
}

func (s *pgxStore) ArchiveProduct(ctx context.Context, id int64, now time.Time) error {
	return s.archive(ctx, "products", id, now)
}

func (s *pgxStore) ListProducts(ctx context.Context, f PageFilter) ([]model.Product, int, error) {
	return listPage(ctx, s.q, productFrom, productCols, "p.id", "p.name", f,
		func(r *sql.Rows) (model.Product, error) { return scanProduct(r) })
}

func (s *pgxStore) GetProductsByIDs(ctx context.Context, ids []int64) (map[int64]*model.Product, error) {
	m := make(map[int64]*model.Product, len(ids))
	if len(ids) == 0 {
		return m, nil
	}
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE p.id = ANY($1)`, productCols, productFrom), ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		pp := p
		m[p.ID] = &pp
	}
	return m, rows.Err()
}

func scanFlorist(r scanner) (model.Florist, error) {
	var f model.Florist
	var ar sql.NullTime
	if err := r.Scan(&f.ID, &f.Name, &f.Phone, &f.Enabled, &ar, &f.Version, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return f, notFoundOrErr(err)
	}
	f.ArchivedAt = ptrTime(ar)
	return f, nil
}

const floristCols = "id, name, phone, enabled, archived_at, version, created_at, updated_at"

func (s *pgxStore) CreateFlorist(ctx context.Context, f *model.Florist) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO florists (name, phone, enabled) VALUES ($1,$2,$3)
		 RETURNING id, version, created_at, updated_at`,
		f.Name, f.Phone, f.Enabled).Scan(&f.ID, &f.Version, &f.CreatedAt, &f.UpdatedAt))
}

func (s *pgxStore) GetFlorist(ctx context.Context, id int64) (*model.Florist, error) {
	f, err := scanFlorist(s.q.QueryRowContext(ctx, `SELECT `+floristCols+` FROM florists WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *pgxStore) UpdateFlorist(ctx context.Context, f *model.Florist) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE florists SET name=$1, phone=$2, enabled=$3, version=version+1, updated_at=now()
		 WHERE id=$4 AND version=$5 AND archived_at IS NULL RETURNING version, updated_at`,
		f.Name, f.Phone, f.Enabled, f.ID, f.Version).Scan(&f.Version, &f.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s.versionErr(ctx, "florists", f.ID, f.Version)
	}
	return err
}

func (s *pgxStore) ArchiveFlorist(ctx context.Context, id int64, now time.Time) error {
	return s.archive(ctx, "florists", id, now)
}

func (s *pgxStore) ListFlorists(ctx context.Context, f PageFilter) ([]model.Florist, int, error) {
	return listPage(ctx, s.q, "florists", floristCols, "id", "name", f,
		func(r *sql.Rows) (model.Florist, error) { return scanFlorist(r) })
}
