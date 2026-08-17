package service

import (
	"context"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

type ReviewDetailInput struct {
	OrderDetailID int64    `json:"order_detail_id"`
	Score         int      `json:"score"`
	Content       string   `json:"content"`
	Images        []string `json:"images"`
	Tags          []string `json:"tags"`
}
type ReviewInput struct {
	OrderID      int64               `json:"order_id"`
	OverallScore int                 `json:"overall_score"`
	Content      string              `json:"content"`
	Images       []string            `json:"images"`
	Details      []ReviewDetailInput `json:"details"`
	Operator     string              `json:"operator"`
}
type ReviewUpdateInput struct {
	OverallScore int                 `json:"overall_score"`
	Content      string              `json:"content"`
	Images       []string            `json:"images"`
	Details      []ReviewDetailInput `json:"details"`
	Version      int                 `json:"version"`
	Operator     string              `json:"operator"`
}

func validScore(score int) bool { return score >= 1 && score <= 5 }
func normalizeTags(tags []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return nil, errs.InvalidArgument("problem tags cannot be empty")
		}
		if seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out, nil
}
func buildReviewDetails(in []ReviewDetailInput, orderDetails []model.OrderDetail) ([]model.ReviewDetail, error) {
	if len(in) == 0 {
		return nil, errs.InvalidArgument("at least one detail review is required")
	}
	byID := map[int64]model.OrderDetail{}
	for _, d := range orderDetails {
		byID[d.ID] = d
	}
	seen := map[int64]bool{}
	out := make([]model.ReviewDetail, 0, len(in))
	for _, x := range in {
		od, ok := byID[x.OrderDetailID]
		if !ok {
			return nil, errs.InvalidArgument("review detail does not belong to order")
		}
		if seen[x.OrderDetailID] {
			return nil, errs.InvalidArgument("order detail can only be reviewed once")
		}
		seen[x.OrderDetailID] = true
		if !validScore(x.Score) {
			return nil, errs.InvalidArgument("detail score must be between 1 and 5")
		}
		tags, err := normalizeTags(x.Tags)
		if err != nil {
			return nil, err
		}
		out = append(out, model.ReviewDetail{OrderDetailID: x.OrderDetailID, ProductID: od.ProductID, ProductName: od.ProductName, Score: x.Score, Content: x.Content, Images: x.Images, Tags: tags})
	}
	return out, nil
}

func (svc *Service) SubmitReview(ctx context.Context, in ReviewInput) (*model.ReviewBundle, error) {
	if in.OrderID <= 0 || !validScore(in.OverallScore) {
		return nil, errs.InvalidArgument("order_id and overall score from 1 to 5 are required")
	}
	o, err := svc.store.GetOrder(ctx, in.OrderID)
	if err != nil {
		return nil, err
	}
	if o.ProcessStatus != model.OrderCompleted {
		return nil, errs.FailedPrecondition("only completed orders can be reviewed")
	}
	orderDetails, err := svc.store.GetOrderDetails(ctx, in.OrderID)
	if err != nil {
		return nil, err
	}
	details, err := buildReviewDetails(in.Details, orderDetails)
	if err != nil {
		return nil, err
	}
	v := &model.Review{OrderID: o.ID, OrderNumber: o.Number, CustomerID: o.CustomerID, CustomerName: o.CustomerName, OverallScore: in.OverallScore, Content: in.Content, Images: in.Images, Status: model.ReviewPending}
	if err := svc.store.CreateReview(ctx, v, details, in.Operator); err != nil {
		return nil, err
	}
	return svc.store.GetReview(ctx, v.ID)
}
func (svc *Service) GetReview(ctx context.Context, id int64) (*model.ReviewBundle, error) {
	return svc.store.GetReview(ctx, id)
}
func (svc *Service) UpdateReview(ctx context.Context, id int64, in ReviewUpdateInput) (*model.ReviewBundle, error) {
	if !validScore(in.OverallScore) {
		return nil, errs.InvalidArgument("overall score must be between 1 and 5")
	}
	old, err := svc.store.GetReview(ctx, id)
	if err != nil {
		return nil, err
	}
	if old.Review.Version != in.Version {
		return nil, errs.Conflict("review version mismatch")
	}
	if old.Review.Status != model.ReviewPending && old.Review.Status != model.ReviewRejected {
		return nil, errs.FailedPrecondition("only pending or rejected reviews can be modified")
	}
	orderDetails, err := svc.store.GetOrderDetails(ctx, old.Review.OrderID)
	if err != nil {
		return nil, err
	}
	details, err := buildReviewDetails(in.Details, orderDetails)
	if err != nil {
		return nil, err
	}
	v := old.Review
	v.OverallScore = in.OverallScore
	v.Content = in.Content
	v.Images = in.Images
	v.Version = in.Version
	if err := svc.store.UpdateReview(ctx, &v, details, in.Operator); err != nil {
		return nil, err
	}
	return svc.store.GetReview(ctx, id)
}
func (svc *Service) ListReviews(ctx context.Context, f store.ReviewFilter) ([]model.Review, int, error) {
	if f.MinScore < 0 || f.MaxScore > 5 {
		return nil, 0, errs.InvalidArgument("score filter must be between 1 and 5")
	}
	return svc.store.ListReviews(ctx, f)
}
func (svc *Service) AuditReview(ctx context.Context, id int64, version int, to, reason, operator string) (*model.ReviewBundle, error) {
	if to != model.ReviewApproved && to != model.ReviewRejected {
		return nil, errs.InvalidArgument("audit status must be approved or rejected")
	}
	v, err := svc.store.GetReview(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Review.Status != model.ReviewPending {
		return nil, errs.FailedPrecondition("only pending reviews can be audited")
	}
	if to == model.ReviewRejected && strings.TrimSpace(reason) == "" {
		return nil, errs.InvalidArgument("rejection reason is required")
	}
	if err := svc.store.TransitionReview(ctx, id, version, model.ReviewPending, to, reason, operator, time.Now()); err != nil {
		return nil, err
	}
	return svc.store.GetReview(ctx, id)
}
func (svc *Service) HideReview(ctx context.Context, id int64, version int, reason, operator string) (*model.ReviewBundle, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, errs.InvalidArgument("hide reason is required")
	}
	if err := svc.store.TransitionReview(ctx, id, version, model.ReviewApproved, model.ReviewHidden, reason, operator, time.Now()); err != nil {
		return nil, err
	}
	return svc.store.GetReview(ctx, id)
}
func (svc *Service) ReplyReview(ctx context.Context, id int64, content, operator string) (*model.ReviewReply, error) {
	if strings.TrimSpace(content) == "" {
		return nil, errs.InvalidArgument("reply content is required")
	}
	v, err := svc.store.GetReview(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Review.Status != model.ReviewApproved {
		return nil, errs.FailedPrecondition("merchant replies require an approved review")
	}
	reply := &model.ReviewReply{ReviewID: id, Content: content, Operator: operator}
	if err := svc.store.CreateReviewReply(ctx, reply); err != nil {
		return nil, err
	}
	return reply, nil
}
func (svc *Service) StatsProductRatings(ctx context.Context, productID int64, limit int) ([]model.ProductRatingStat, error) {
	return svc.store.StatsProductRatings(ctx, productID, limit)
}
func (svc *Service) StatsRatingDistribution(ctx context.Context, productID int64) ([]model.RatingDistribution, error) {
	return svc.store.StatsRatingDistribution(ctx, productID)
}
func (svc *Service) StatsReviewTags(ctx context.Context, limit int) ([]model.ReviewTagStat, error) {
	return svc.store.StatsReviewTags(ctx, limit)
}
func (svc *Service) StatsPendingFeedback(ctx context.Context) (*model.PendingFeedbackStat, error) {
	return svc.store.StatsPendingFeedback(ctx)
}
