package service

import (
	"testing"

	"flower-order-api/internal/model"
)

func TestBuildReviewDetails(t *testing.T) {
	orderDetails := []model.OrderDetail{{ID: 10, ProductID: 3, ProductName: "Rose"}, {ID: 11, ProductID: 4, ProductName: "Lily"}}
	got, err := buildReviewDetails([]ReviewDetailInput{{OrderDetailID: 10, Score: 5, Tags: []string{" fresh ", "fresh", "packing"}}}, orderDetails)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ProductID != 3 || len(got[0].Tags) != 2 || got[0].Tags[0] != "fresh" {
		t.Fatalf("unexpected details: %+v", got)
	}
	if _, err := buildReviewDetails([]ReviewDetailInput{{OrderDetailID: 99, Score: 5}}, orderDetails); err == nil {
		t.Fatal("foreign order detail should be rejected")
	}
	if _, err := buildReviewDetails([]ReviewDetailInput{{OrderDetailID: 10, Score: 0}}, orderDetails); err == nil {
		t.Fatal("score outside 1..5 should be rejected")
	}
}

func TestNormalizeTags(t *testing.T) {
	if _, err := normalizeTags([]string{"quality", " "}); err == nil {
		t.Fatal("blank tag should be rejected")
	}
	got, err := normalizeTags([]string{"delay", "delay"})
	if err != nil || len(got) != 1 {
		t.Fatalf("duplicate tags were not normalized: %v, %v", got, err)
	}
}
