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

const reviewCols = `id,order_id,order_number,customer_id,customer_name,overall_score,content,images,status,version,created_at,updated_at`

func scanReview(r scanner) (*model.Review, error) {
	v := &model.Review{}
	var images []byte
	err := r.Scan(&v.ID, &v.OrderID, &v.OrderNumber, &v.CustomerID, &v.CustomerName, &v.OverallScore, &v.Content, &images, &v.Status, &v.Version, &v.CreatedAt, &v.UpdatedAt)
	if err == nil {
		_ = json.Unmarshal(images, &v.Images)
	}
	return v, notFoundOrErr(err)
}
func jsonValue(v any) []byte { b, _ := json.Marshal(v); return b }
func (s *pgxStore) insertReviewDetails(ctx context.Context, reviewID int64, details []model.ReviewDetail) error {
	for i := range details {
		d := &details[i]
		d.ReviewID = reviewID
		if err := s.q.QueryRowContext(ctx, `INSERT INTO review_details(review_id,order_detail_id,product_id,product_name,score,content,images) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`, reviewID, d.OrderDetailID, d.ProductID, d.ProductName, d.Score, d.Content, jsonValue(d.Images)).Scan(&d.ID); err != nil {
			return err
		}
		for _, tag := range d.Tags {
			if _, err := s.q.ExecContext(ctx, `INSERT INTO review_tags(review_id,review_detail_id,tag) VALUES($1,$2,$3)`, reviewID, d.ID, tag); err != nil {
				return err
			}
		}
	}
	return nil
}
func (s *pgxStore) CreateReview(ctx context.Context, v *model.Review, details []model.ReviewDetail, operator string) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		if err := tx.q.QueryRowContext(ctx, `INSERT INTO reviews(order_id,order_number,customer_id,customer_name,overall_score,content,images,status) VALUES($1,$2,$3,$4,$5,$6,$7,'pending') RETURNING id,version,created_at,updated_at`, v.OrderID, v.OrderNumber, v.CustomerID, v.CustomerName, v.OverallScore, v.Content, jsonValue(v.Images)).Scan(&v.ID, &v.Version, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return err
		}
		v.Status = model.ReviewPending
		if err := tx.insertReviewDetails(ctx, v.ID, details); err != nil {
			return err
		}
		_, err := tx.q.ExecContext(ctx, `INSERT INTO review_audits(review_id,from_status,to_status,reason,operator) VALUES($1,'','pending','submitted',$2)`, v.ID, operator)
		return err
	})
}
func (s *pgxStore) GetReview(ctx context.Context, id int64) (*model.ReviewBundle, error) {
	v, err := scanReview(s.q.QueryRowContext(ctx, `SELECT `+reviewCols+` FROM reviews WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := s.q.QueryContext(ctx, `SELECT id,review_id,order_detail_id,product_id,product_name,score,content,images FROM review_details WHERE review_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	details := []model.ReviewDetail{}
	for rows.Next() {
		var d model.ReviewDetail
		var images []byte
		if err := rows.Scan(&d.ID, &d.ReviewID, &d.OrderDetailID, &d.ProductID, &d.ProductName, &d.Score, &d.Content, &images); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(images, &d.Images)
		details = append(details, d)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range details {
		tagRows, err := s.q.QueryContext(ctx, `SELECT tag FROM review_tags WHERE review_detail_id=$1 ORDER BY id`, details[i].ID)
		if err != nil {
			return nil, err
		}
		details[i].Tags = []string{}
		for tagRows.Next() {
			var tag string
			if err := tagRows.Scan(&tag); err != nil {
				tagRows.Close()
				return nil, err
			}
			details[i].Tags = append(details[i].Tags, tag)
		}
		if err := tagRows.Close(); err != nil {
			return nil, err
		}
	}
	replyRows, err := s.q.QueryContext(ctx, `SELECT id,review_id,content,operator,created_at FROM review_replies WHERE review_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	replies, err := collect(replyRows, func(r *sql.Rows) (model.ReviewReply, error) {
		var x model.ReviewReply
		return x, r.Scan(&x.ID, &x.ReviewID, &x.Content, &x.Operator, &x.CreatedAt)
	})
	replyRows.Close()
	if err != nil {
		return nil, err
	}
	auditRows, err := s.q.QueryContext(ctx, `SELECT id,review_id,from_status,to_status,reason,operator,created_at FROM review_audits WHERE review_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	audits, err := collect(auditRows, func(r *sql.Rows) (model.ReviewAudit, error) {
		var x model.ReviewAudit
		return x, r.Scan(&x.ID, &x.ReviewID, &x.FromStatus, &x.ToStatus, &x.Reason, &x.Operator, &x.CreatedAt)
	})
	auditRows.Close()
	if err != nil {
		return nil, err
	}
	return &model.ReviewBundle{Review: *v, Details: details, Replies: replies, Audits: audits}, nil
}
func (s *pgxStore) UpdateReview(ctx context.Context, v *model.Review, details []model.ReviewDetail, operator string) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		var from string
		var currentVersion int
		err := tx.q.QueryRowContext(ctx, `SELECT status,version FROM reviews WHERE id=$1 FOR UPDATE`, v.ID).Scan(&from, &currentVersion)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NotFound("review not found")
		}
		if err != nil {
			return err
		}
		if currentVersion != v.Version || (from != model.ReviewPending && from != model.ReviewRejected) {
			return errs.Conflict("review version mismatch or cannot be modified")
		}
		err = tx.q.QueryRowContext(ctx, `UPDATE reviews SET overall_score=$1,content=$2,images=$3,status='pending',version=version+1,updated_at=now() WHERE id=$4 AND version=$5 RETURNING version,updated_at`, v.OverallScore, v.Content, jsonValue(v.Images), v.ID, v.Version).Scan(&v.Version, &v.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.Conflict("review version mismatch or cannot be modified")
		}
		if err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM review_tags WHERE review_id=$1`, v.ID); err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM review_details WHERE review_id=$1`, v.ID); err != nil {
			return err
		}
		if err := tx.insertReviewDetails(ctx, v.ID, details); err != nil {
			return err
		}
		_, err = tx.q.ExecContext(ctx, `INSERT INTO review_audits(review_id,from_status,to_status,reason,operator) VALUES($1,$2,'pending','modified',$3)`, v.ID, from, operator)
		return err
	})
}
func (s *pgxStore) ListReviews(ctx context.Context, f ReviewFilter) ([]model.Review, int, error) {
	conds, args := []string{"1=1"}, []any{}
	add := func(c string, v any) { args = append(args, v); conds = append(conds, fmt.Sprintf(c, len(args))) }
	if f.OrderID != 0 {
		add("r.order_id=$%d", f.OrderID)
	}
	if f.CustomerID != 0 {
		add("r.customer_id=$%d", f.CustomerID)
	}
	if f.ProductID != 0 {
		add("EXISTS(SELECT 1 FROM review_details d WHERE d.review_id=r.id AND d.product_id=$%d)", f.ProductID)
	}
	if f.Status != "" {
		add("r.status=$%d", f.Status)
	}
	if f.MinScore > 0 {
		add("r.overall_score>=$%d", f.MinScore)
	}
	if f.MaxScore > 0 {
		add("r.overall_score<=$%d", f.MaxScore)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM reviews r"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT r.%s FROM reviews r%s ORDER BY r.id DESC LIMIT $%d OFFSET $%d`, strings.ReplaceAll(reviewCols, `,`, `,r.`), where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.Review, error) {
		v, e := scanReview(r)
		if e != nil {
			return model.Review{}, e
		}
		return *v, nil
	})
	return items, total, err
}
func (s *pgxStore) TransitionReview(ctx context.Context, id int64, version int, from, to, reason, operator string, now time.Time) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		res, err := tx.q.ExecContext(ctx, `UPDATE reviews SET status=$1,version=version+1,updated_at=$2 WHERE id=$3 AND version=$4 AND status=$5`, to, now, id, version, from)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errs.Conflict("review version or status mismatch")
		}
		_, err = tx.q.ExecContext(ctx, `INSERT INTO review_audits(review_id,from_status,to_status,reason,operator,created_at) VALUES($1,$2,$3,$4,$5,$6)`, id, from, to, reason, operator, now)
		return err
	})
}
func (s *pgxStore) CreateReviewReply(ctx context.Context, v *model.ReviewReply) error {
	return s.q.QueryRowContext(ctx, `INSERT INTO review_replies(review_id,content,operator) VALUES($1,$2,$3) RETURNING id,created_at`, v.ReviewID, v.Content, v.Operator).Scan(&v.ID, &v.CreatedAt)
}
func (s *pgxStore) StatsProductRatings(ctx context.Context, productID int64, limit int) ([]model.ProductRatingStat, error) {
	if limit <= 0 {
		limit = 20
	}
	where := ""
	args := []any{}
	if productID != 0 {
		args = append(args, productID)
		where = " AND d.product_id=$1"
	}
	args = append(args, limit)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT d.product_id,max(d.product_name),round(avg(d.score)::numeric,2)::float8,count(*)::int FROM review_details d JOIN reviews r ON r.id=d.review_id WHERE r.status='approved'%s GROUP BY d.product_id ORDER BY avg(d.score) DESC,count(*) DESC LIMIT $%d`, where, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ProductRatingStat, error) {
		var v model.ProductRatingStat
		return v, r.Scan(&v.ProductID, &v.ProductName, &v.Average, &v.Count)
	})
}
func (s *pgxStore) StatsRatingDistribution(ctx context.Context, productID int64) ([]model.RatingDistribution, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT scores.score,COALESCE(count(d.id),0)::int FROM generate_series(1,5) scores(score) LEFT JOIN review_details d ON d.score=scores.score AND ($1=0 OR d.product_id=$1) LEFT JOIN reviews r ON r.id=d.review_id AND r.status='approved' GROUP BY scores.score ORDER BY scores.score`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.RatingDistribution, error) {
		var v model.RatingDistribution
		return v, r.Scan(&v.Score, &v.Count)
	})
}
func (s *pgxStore) StatsReviewTags(ctx context.Context, limit int) ([]model.ReviewTagStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx, `SELECT t.tag,count(*)::int FROM review_tags t JOIN reviews r ON r.id=t.review_id WHERE r.status='approved' GROUP BY t.tag ORDER BY count(*) DESC,t.tag LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ReviewTagStat, error) {
		var v model.ReviewTagStat
		return v, r.Scan(&v.Tag, &v.Count)
	})
}
func (s *pgxStore) StatsPendingFeedback(ctx context.Context) (*model.PendingFeedbackStat, error) {
	v := &model.PendingFeedbackStat{}
	err := s.q.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE r.status='pending')::int,count(*) FILTER(WHERE r.status='approved' AND NOT EXISTS(SELECT 1 FROM review_replies rr WHERE rr.review_id=r.id))::int FROM reviews r`).Scan(&v.PendingReviews, &v.UnrepliedApproved)
	v.Total = v.PendingReviews + v.UnrepliedApproved
	return v, err
}
