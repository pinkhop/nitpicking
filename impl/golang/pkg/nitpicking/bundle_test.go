package nitpicking

import "testing"

func TestCompareOperationStamp_OrdersBy4TupleUnsignedUTF8(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		left  Operation
		right Operation
		want  int
	}{
		{
			name:  "physical_ms ascending",
			left:  Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 5}, ReplicaID: "z", OpID: "z"},
			right: Operation{HLC: HLC{PhysicalMS: 2000, LogicalCounter: 0}, ReplicaID: "a", OpID: "a"},
			want:  -1,
		},
		{
			name:  "logical_counter ascending when physical_ms equal",
			left:  Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 0}, ReplicaID: "z", OpID: "z"},
			right: Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "a", OpID: "a"},
			want:  -1,
		},
		{
			name:  "replica_id unsigned UTF-8 byte order uppercase before lowercase",
			left:  Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "R-B", OpID: "op-3"},
			right: Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "r-a", OpID: "op-0"},
			want:  -1,
		},
		{
			name:  "op_id ascending when first three equal",
			left:  Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "R-B", OpID: "op-2"},
			right: Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "R-B", OpID: "op-3"},
			want:  -1,
		},
		{
			name:  "equal stamps return zero",
			left:  Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "R-B", OpID: "op-2"},
			right: Operation{HLC: HLC{PhysicalMS: 1000, LogicalCounter: 1}, ReplicaID: "R-B", OpID: "op-2"},
			want:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := CompareOperationStamp(tc.left, tc.right)

			// Then
			if got != tc.want {
				t.Fatalf("CompareOperationStamp() = %d, want %d", got, tc.want)
			}
		})
	}
}
