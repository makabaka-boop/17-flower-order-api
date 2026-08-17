package store

import (
	"testing"

	"flower-order-api/internal/model"
)

func TestPromotionDiscount(t *testing.T) {
	tests := []struct {
		name     string
		p        model.Promotion
		eligible int64
		want     int64
	}{
		{"threshold not met", model.Promotion{Type: model.PromotionFullReduction, ThresholdAmount: 5000, DiscountValue: 1000}, 4999, 0},
		{"full reduction", model.Promotion{Type: model.PromotionFullReduction, ThresholdAmount: 5000, DiscountValue: 1000}, 6000, 1000},
		{"twenty percent off", model.Promotion{Type: model.PromotionDiscount, DiscountValue: 8000}, 5000, 1000},
		{"fixed capped", model.Promotion{Type: model.PromotionFixed, DiscountValue: 9000}, 3000, 3000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := promotionDiscount(&tt.p, tt.eligible); got != tt.want {
				t.Fatalf("promotionDiscount()=%d, want %d", got, tt.want)
			}
		})
	}
}
