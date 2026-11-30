package overture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sync"

	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/format"
)

// ErrSchemaChanged is returned when the newest Overture Maps release lacks a
// column read by this package or changes its Parquet type.
var ErrSchemaChanged = errors.New("overture places schema changed")

// readBufferSize overrides parquet-go's 4 KB default so column chunks are read
// in large network requests rather than thousands of tiny range reads.
const readBufferSize = 4 << 20

const rowBatchSize = 256

type placeRow struct {
	ID              string       `parquet:"id,optional"`
	Confidence      float64      `parquet:"confidence,optional"`
	Websites        []string     `parquet:"websites,list,optional" parquet-element:",optional"`
	Addresses       []addressRow `parquet:"addresses,list,optional" parquet-element:",optional"`
	Names           namesRow     `parquet:"names,optional"`
	OperatingStatus string       `parquet:"operating_status,optional"`
	BasicCategory   string       `parquet:"basic_category,optional"`
	BBox            *bboxRow     `parquet:"bbox,optional"`
}

type addressRow struct {
	Locality string `parquet:"locality,optional"`
	Country  string `parquet:"country,optional"`
}

type namesRow struct {
	Primary string `parquet:"primary,optional"`
}

type bboxRow struct {
	XMin *float64 `parquet:"xmin,optional"`
	XMax *float64 `parquet:"xmax,optional"`
	YMin *float64 `parquet:"ymin,optional"`
	YMax *float64 `parquet:"ymax,optional"`
}

var targetPlaceSchema = sync.OnceValue(func() *parquet.Schema {
	return parquet.SchemaOf(new(placeRow))
})

type bboxCols struct {
	xmin, xmax, ymin, ymax int
}

// rangeReaderAt serves parquet-go random reads via one HTTP Range GET per ReadAt.
type rangeReaderAt struct {
	ctx    context.Context
	client *http.Client
	url    string
	size   int64
}

func (r *rangeReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative read offset %d", off)
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= r.size {
		return 0, io.EOF
	}
	end := min(off+int64(len(p))-1, r.size-1)
	want := int(end - off + 1)

	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, end))

	resp, err := r.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range %d-%d: unexpected status %s", off, end, resp.Status)
	}
	n, err := io.ReadFull(resp.Body, p[:want])
	if err != nil {
		return n, fmt.Errorf("reading range %d-%d: %w", off, end, err)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func resolveFileSize(ctx context.Context, client *http.Client, rawURL string, known int64) (int64, error) {
	if known > 0 {
		return known, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HEAD %s answered %s", req.URL.Host, resp.Status)
	}
	if resp.ContentLength <= 0 {
		return 0, fmt.Errorf("HEAD %s returned no Content-Length", req.URL.Host)
	}
	return resp.ContentLength, nil
}

func readFilePlaces(ctx context.Context, client *http.Client, item stacItem, area [4]float64, catSet map[string]struct{}) ([]Place, error) {
	size, err := resolveFileSize(ctx, client, item.href, item.size)
	if err != nil {
		return nil, err
	}
	ra := &rangeReaderAt{ctx: ctx, client: client, url: item.href, size: size}
	f, err := parquet.OpenFile(ra, size, parquet.ReadBufferSize(readBufferSize), parquet.SkipPageIndex(true))
	if err != nil {
		return nil, fmt.Errorf("opening overture parquet: %w", err)
	}

	cols, err := validateSchema(f.Schema())
	if err != nil {
		return nil, err
	}
	target := targetPlaceSchema()
	conv, err := parquet.Convert(target, f.Schema())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSchemaChanged, err)
	}

	metaGroups := f.Metadata().RowGroups
	rowGroups := f.RowGroups()
	var out []Place
	for i, rg := range rowGroups {
		if i < len(metaGroups) && !rowGroupOverlaps(metaGroups[i], cols, area) {
			continue
		}
		matched, err := readRowGroup(parquet.ConvertRowGroup(rg, conv), target, area, catSet)
		if err != nil {
			return nil, err
		}
		out = append(out, matched...)
	}
	return out, nil
}

func readRowGroup(rg parquet.RowGroup, schema *parquet.Schema, area [4]float64, catSet map[string]struct{}) ([]Place, error) {
	rows := rg.Rows()
	defer rows.Close()

	buf := make([]parquet.Row, rowBatchSize)
	var out []Place
	for {
		n, err := rows.ReadRows(buf)
		for _, raw := range buf[:n] {
			var pr placeRow
			if rerr := schema.Reconstruct(&pr, raw); rerr != nil {
				return nil, fmt.Errorf("decoding overture row: %w", rerr)
			}
			if pl, ok := rowToPlace(pr, area, catSet); ok {
				out = append(out, pl)
			}
		}
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading overture row group: %w", err)
		}
	}
}

func validateSchema(s *parquet.Schema) (bboxCols, error) {
	type colCheck struct {
		path   []string
		rep    int
		double bool
	}
	required := []colCheck{
		{path: []string{"id"}},
		{path: []string{"names", "primary"}},
		{path: []string{"basic_category"}},
		{path: []string{"operating_status"}},
		{path: []string{"confidence"}, double: true},
		{path: []string{"websites", "list", "element"}, rep: 1},
		{path: []string{"addresses", "list", "element", "locality"}, rep: 1},
		{path: []string{"addresses", "list", "element", "country"}, rep: 1},
		{path: []string{"bbox", "xmin"}, double: true},
		{path: []string{"bbox", "xmax"}, double: true},
		{path: []string{"bbox", "ymin"}, double: true},
		{path: []string{"bbox", "ymax"}, double: true},
	}

	var cols bboxCols
	for _, c := range required {
		lc, ok := s.Lookup(c.path...)
		if !ok {
			return bboxCols{}, fmt.Errorf("%w: missing column %v", ErrSchemaChanged, c.path)
		}
		if lc.MaxRepetitionLevel != c.rep {
			return bboxCols{}, fmt.Errorf("%w: column %v repetition level %d, want %d", ErrSchemaChanged, c.path, lc.MaxRepetitionLevel, c.rep)
		}
		if c.double && !isDoubleLeaf(lc.Node) {
			return bboxCols{}, fmt.Errorf("%w: column %v is not double", ErrSchemaChanged, c.path)
		}
		if !c.double && !isStringLeaf(lc.Node) {
			return bboxCols{}, fmt.Errorf("%w: column %v is not string", ErrSchemaChanged, c.path)
		}
		if len(c.path) == 2 && c.path[0] == "bbox" {
			switch c.path[1] {
			case "xmin":
				cols.xmin = lc.ColumnIndex
			case "xmax":
				cols.xmax = lc.ColumnIndex
			case "ymin":
				cols.ymin = lc.ColumnIndex
			case "ymax":
				cols.ymax = lc.ColumnIndex
			}
		}
	}
	return cols, nil
}

func isDoubleLeaf(n parquet.Node) bool {
	return n.Leaf() && n.Type().Kind() == parquet.Double
}

func isStringLeaf(n parquet.Node) bool {
	if !n.Leaf() || n.Type().Kind() != parquet.ByteArray {
		return false
	}
	lt := n.Type().LogicalType()
	if lt == nil {
		return false
	}
	_, ok := lt.Value.(*format.StringType)
	return ok
}

// rowGroupOverlaps returns false only when bbox column statistics prove no row
// in rg can fall inside area. Missing or NaN statistics fail open.
func rowGroupOverlaps(rg format.RowGroup, cols bboxCols, area [4]float64) bool {
	if v, ok := columnStatDouble(rg, cols.xmin, true); ok && v > area[2] {
		return false
	}
	if v, ok := columnStatDouble(rg, cols.xmax, false); ok && v < area[0] {
		return false
	}
	if v, ok := columnStatDouble(rg, cols.ymin, true); ok && v > area[3] {
		return false
	}
	if v, ok := columnStatDouble(rg, cols.ymax, false); ok && v < area[1] {
		return false
	}
	return true
}

func columnStatDouble(rg format.RowGroup, colIdx int, wantMin bool) (float64, bool) {
	if colIdx < 0 || colIdx >= len(rg.Columns) {
		return 0, false
	}
	st := rg.Columns[colIdx].MetaData.Statistics
	var raw []byte
	if wantMin {
		raw = st.MinValue
		if len(raw) == 0 {
			raw = st.Min
		}
	} else {
		raw = st.MaxValue
		if len(raw) == 0 {
			raw = st.Max
		}
	}
	if len(raw) != 8 {
		return 0, false
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(raw))
	if math.IsNaN(v) {
		return 0, false
	}
	return v, true
}
