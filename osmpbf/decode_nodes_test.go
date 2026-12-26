package osmpbf

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf/internal/osmpbf"
	"google.golang.org/protobuf/proto"
)

// pbfWithNodes returns a PBF stream with a data block containing plain nodes,
// i.e. not dense, followed by a way.
func pbfWithNodes(t *testing.T, nodes ...*osmpbf.Node) []byte {
	t.Helper()

	var buf bytes.Buffer

	header, err := proto.Marshal(&osmpbf.HeaderBlock{
		RequiredFeatures: []string{"OsmSchema-V0.6"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFileBlock(t, &buf, "OSMHeader", header)

	// partial to be able to leave out required fields
	block, err := proto.MarshalOptions{AllowPartial: true}.Marshal(&osmpbf.PrimitiveBlock{
		Stringtable:     &osmpbf.StringTable{S: []string{"", "amenity", "cafe", "name", "Zoë", "mapper"}},
		Granularity:     proto.Int32(1000),
		DateGranularity: proto.Int32(500),
		LatOffset:       proto.Int64(2_000_000_000),
		LonOffset:       proto.Int64(-3_000_000_000),
		Primitivegroup: []*osmpbf.PrimitiveGroup{
			{Nodes: nodes},
			{Ways: []*osmpbf.Way{{Id: proto.Int64(7), Refs: []int64{1}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFileBlock(t, &buf, "OSMData", block)

	return buf.Bytes()
}

func plainNodes() []*osmpbf.Node {
	return []*osmpbf.Node{
		{
			Id:   proto.Int64(101),
			Keys: []uint32{1, 3},
			Vals: []uint32{2, 4},
			Info: &osmpbf.Info{
				Version:   proto.Int32(3),
				Timestamp: proto.Int64(2_800_000_001),
				Changeset: proto.Int64(12345),
				Uid:       proto.Int32(42),
				UserSid:   proto.Uint32(5),
			},
			Lat: proto.Int64(48_500_000),
			Lon: proto.Int64(-7_250_000),
		},
		{
			// ids and locations are not delta encoded
			Id:  proto.Int64(-100),
			Lat: proto.Int64(-1_000_000),
			Lon: proto.Int64(4_000_000),
		},
		{
			// deleted nodes may not have a location
			Id: proto.Int64(102),
			Info: &osmpbf.Info{
				Version: proto.Int32(2),
				Visible: proto.Bool(false),
			},
		},
	}
}

func scanAll(t *testing.T, scanner *Scanner) osm.Objects {
	t.Helper()
	defer scanner.Close()

	var objects osm.Objects
	for scanner.Scan() {
		objects = append(objects, scanner.Object())
	}

	if err := scanner.Err(); err != nil {
		t.Fatalf("scan error: %v", err)
	}

	return objects
}

func TestScanner_plainNodes(t *testing.T) {
	data := pbfWithNodes(t, plainNodes()...)

	tagged := &osm.Node{
		ID:          101,
		Lat:         50.5,
		Lon:         -10.25,
		User:        "mapper",
		UserID:      42,
		Visible:     true,
		Version:     3,
		ChangesetID: 12345,
		Timestamp:   time.Date(2014, 5, 13, 16, 53, 20, 500_000_000, time.UTC),
		Tags:        osm.Tags{{Key: "amenity", Value: "cafe"}, {Key: "name", Value: "Zoë"}},
	}
	negative := &osm.Node{ID: -100, Lat: 1, Lon: 1, Visible: true}
	deleted := &osm.Node{ID: 102, Version: 2}
	way := &osm.Way{ID: 7, Visible: true, Nodes: osm.WayNodes{{ID: 1}}}

	t.Run("all", func(t *testing.T) {
		objects := scanAll(t, New(context.Background(), bytes.NewReader(data), 1))

		expected := osm.Objects{tagged, negative, deleted, way}
		if !reflect.DeepEqual(objects, expected) {
			t.Errorf("incorrect objects")
			t.Logf("%+v", objects)
			t.Logf("%+v", expected)
		}
	})

	t.Run("filter", func(t *testing.T) {
		scanner := New(context.Background(), bytes.NewReader(data), 1)
		scanner.FilterNode = func(n *osm.Node) bool { return n.ID < 0 }

		// nothing of the node filtered out before should be left
		objects := scanAll(t, scanner)
		if expected := (osm.Objects{negative, way}); !reflect.DeepEqual(objects, expected) {
			t.Errorf("incorrect objects: %+v", objects)
		}
	})

	t.Run("skip", func(t *testing.T) {
		scanner := New(context.Background(), bytes.NewReader(data), 1)
		scanner.SkipNodes = true

		objects := scanAll(t, scanner)
		if expected := (osm.Objects{way}); !reflect.DeepEqual(objects, expected) {
			t.Errorf("incorrect objects: %+v", objects)
		}
	})
}

func TestScanner_plainNodes_missingFields(t *testing.T) {
	cases := []struct {
		name string
		node *osmpbf.Node
		err  string
	}{
		{
			name: "id",
			node: &osmpbf.Node{Lat: proto.Int64(1), Lon: proto.Int64(1)},
			err:  "did not contain an id",
		},
		{
			name: "latitude",
			node: &osmpbf.Node{Id: proto.Int64(1), Lon: proto.Int64(1)},
			err:  "did not contain a latitude",
		},
		{
			name: "longitude",
			node: &osmpbf.Node{Id: proto.Int64(1), Lat: proto.Int64(1)},
			err:  "did not contain a longitude",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := pbfWithNodes(t, tc.node)

			scanner := New(context.Background(), bytes.NewReader(data), 1)
			defer scanner.Close()

			for scanner.Scan() {
			}

			if err := scanner.Err(); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("incorrect error: %v", err)
			}
		})
	}
}
