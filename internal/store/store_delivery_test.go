package store

import (
	"reflect"
	"strings"
	"testing"
)

func TestDeliveryWhereUsesDatabaseTimeExpressions(t *testing.T) {
	where, args := deliveryWhere(DeliveryFilter{
		OrderID: 12, Courier: 34, Status: "assigned", ZoneID: 56,
		Today: true, Overdue: true,
	})

	wantArgs := []any{int64(12), int64(34), "assigned", int64(56)}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
	for _, fragment := range []string{
		"d.order_id=$1", "d.courier_id=$2", "d.status=$3", "d.zone_id=$4",
		"o.delivery_at::date = current_date", "d.estimated_at < now()",
	} {
		if !strings.Contains(where, fragment) {
			t.Errorf("where clause %q does not contain %q", where, fragment)
		}
	}
	if strings.Contains(where, "$5") {
		t.Fatalf("database time expressions must not consume bind parameters: %q", where)
	}
}
