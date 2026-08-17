package service

import (
	"testing"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

func TestBuildAftersaleDetailsMergesDuplicateOrderDetails(t *testing.T) {
	detailMap := map[int64]*model.OrderDetail{
		10: {ID: 10, ProductID: 2, ProductName: "bouquet", Quantity: 3},
	}

	got, err := buildAftersaleDetails([]AftersaleDetailInput{
		{OrderDetailID: 10, Quantity: 1},
		{OrderDetailID: 10, Quantity: 2},
	}, detailMap)
	if err != nil {
		t.Fatalf("buildAftersaleDetails returned error: %v", err)
	}
	if len(got) != 1 || got[0].OrderDetailID != 10 || got[0].Quantity != 3 {
		t.Fatalf("details = %+v, want one merged detail with quantity 3", got)
	}
}

func TestBuildAftersaleDetailsRejectsDuplicateQuantityOverOrderDetail(t *testing.T) {
	detailMap := map[int64]*model.OrderDetail{
		10: {ID: 10, ProductID: 2, ProductName: "bouquet", Quantity: 3},
	}

	_, err := buildAftersaleDetails([]AftersaleDetailInput{
		{OrderDetailID: 10, Quantity: 2},
		{OrderDetailID: 10, Quantity: 2},
	}, detailMap)
	if err == nil {
		t.Fatal("expected combined duplicate quantity to be rejected")
	}
	if appErr := errs.As(err); appErr == nil || appErr.Code != errs.CodeInvalidArgument {
		t.Fatalf("error = %v, want INVALID_ARGUMENT", err)
	}
}
