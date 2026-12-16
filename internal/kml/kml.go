package kml

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// MaxUploadBytes enforces the 5 MB hard upload limit per SPEC_P1.
const MaxUploadBytes int64 = 5 << 20

var (
	// ErrTooLarge is returned when the uploaded KML/KMZ exceeds MaxUploadBytes.
	ErrTooLarge = errors.New("kml/kmz exceeds 5 MB limit")
	// ErrInvalidKML is returned on malformed XML or missing coordinates.
	ErrInvalidKML = errors.New("invalid or empty kml route")
)

// Coord represents a geographic point [lon, lat] per GeoJSON convention.
type Coord [2]float64

// ParsedRoute holds streaming-extracted geometry and total route distance.
type ParsedRoute struct {
	Name           string  `json:"name"`
	PointCount     int     `json:"point_count"`
	DistanceKM     float64 `json:"distance_km"`
	GeoJSONSummary string  `json:"geojson_summary"`
}

// LinkBudgetInput defines optical attenuation parameters.
type LinkBudgetInput struct {
	DistanceKM     float64 `json:"distance_km"`
	WavelengthNM   int     `json:"wavelength_nm"`
	SpliceCount    *int    `json:"splice_count,omitempty"`
	ConnectorCount *int    `json:"connector_count,omitempty"`
	SplitterRatio  string  `json:"splitter_ratio,omitempty"`
}

// LinkBudgetResult summarizes computed attenuation and SOP status.
type LinkBudgetResult struct {
	WavelengthNM  int     `json:"wavelength_nm"`
	DistanceKM    float64 `json:"distance_km"`
	FiberLossDB   float64 `json:"fiber_loss_db"`
	SpliceCount   int     `json:"splice_count"`
	SpliceLossDB  float64 `json:"splice_loss_db"`
	ConnectorCnt  int     `json:"connector_count"`
	ConnectorLoss float64 `json:"connector_loss_db"`
	SplitterRatio string  `json:"splitter_ratio"`
	SplitterLoss  float64 `json:"splitter_loss_db"`
	TotalLossDB   float64 `json:"total_loss_db"`
	SOPStatus     string  `json:"sop_status"`
}

var splitterLossMap = map[string]float64{
	"":     0,
	"none": 0,
	"1:2":  3.5,
	"1:4":  7.2,
	"1:8":  10.5,
	"1:16": 13.5,
	"1:32": 17.0,
	"1:64": 20.5,
}

// ReadAndParse enforces maxBytes before streaming-parsing a KML or KMZ payload.
func ReadAndParse(r io.Reader, filename string, maxBytes int64) (ParsedRoute, error) {
	if maxBytes <= 0 {
		maxBytes = MaxUploadBytes
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return ParsedRoute{}, fmt.Errorf("read upload: %w", err)
	}
	if int64(len(raw)) > maxBytes {
		return ParsedRoute{}, ErrTooLarge
	}
	if len(raw) == 0 {
		return ParsedRoute{}, ErrInvalidKML
	}

	isKMZ := strings.HasSuffix(strings.ToLower(filename), ".kmz") || bytes.HasPrefix(raw, []byte("PK\x03\x04"))
	if isKMZ {
		return parseKMZBytes(raw, maxBytes*2)
	}
	return parseKMLStream(bytes.NewReader(raw))
}

func parseKMZBytes(raw []byte, maxDecompressed int64) (ParsedRoute, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return ParsedRoute{}, fmt.Errorf("%w: invalid zip", ErrInvalidKML)
	}
	var target *zip.File
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		if !strings.HasSuffix(lower, ".kml") {
			continue
		}
		if strings.EqualFold(f.Name, "doc.kml") {
			target = f
			break
		}
		if target == nil {
			target = f
		}
	}
	if target == nil {
		return ParsedRoute{}, fmt.Errorf("%w: no .kml entry in kmz", ErrInvalidKML)
	}
	rc, err := target.Open()
	if err != nil {
		return ParsedRoute{}, fmt.Errorf("%w: open kmz entry", ErrInvalidKML)
	}
	defer rc.Close()

	return parseKMLStream(io.LimitReader(rc, maxDecompressed))
}

func parseKMLStream(r io.Reader) (ParsedRoute, error) {
	dec := xml.NewDecoder(r)

	var routeName string
	var totalKM float64
	var allCoords []Coord
	var stack []string
	var inLineString bool

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ParsedRoute{}, fmt.Errorf("%w: %v", ErrInvalidKML, err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			stack = append(stack, el.Name.Local)
			if el.Name.Local == "LineString" {
				inLineString = true
			} else if el.Name.Local == "name" && routeName == "" && hasParent(stack, "Document", "Placemark", "Folder") {
				var nameVal string
				if err := dec.DecodeElement(&nameVal, &el); err == nil {
					routeName = strings.TrimSpace(nameVal)
				}
				stack = stack[:len(stack)-1]
			} else if el.Name.Local == "coordinates" {
				var coordText string
				if err := dec.DecodeElement(&coordText, &el); err != nil {
					return ParsedRoute{}, fmt.Errorf("%w: bad coordinates", ErrInvalidKML)
				}
				stack = stack[:len(stack)-1]
				pts := parseCoordinateTuples(coordText)
				if len(pts) > 0 {
					if inLineString && len(pts) > 1 {
						for i := 1; i < len(pts); i++ {
							totalKM += haversineKM(pts[i-1][1], pts[i-1][0], pts[i][1], pts[i][0])
						}
					}
					allCoords = append(allCoords, pts...)
				}
			}
		case xml.EndElement:
			if el.Name.Local == "LineString" {
				inLineString = false
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}

	if len(allCoords) == 0 {
		return ParsedRoute{}, ErrInvalidKML
	}
	// If file only had Point coordinates (no LineString), sum sequential point distance.
	if totalKM == 0 && len(allCoords) > 1 {
		for i := 1; i < len(allCoords); i++ {
			totalKM += haversineKM(allCoords[i-1][1], allCoords[i-1][0], allCoords[i][1], allCoords[i][0])
		}
	}

	decimated := decimateCoords(allCoords, 200)
	geo := map[string]any{
		"type": "FeatureCollection",
		"features": []map[string]any{
			{
				"type": "Feature",
				"properties": map[string]any{
					"name": routeName,
				},
				"geometry": map[string]any{
					"type":        "LineString",
					"coordinates": decimated,
				},
			},
		},
	}
	geoBytes, _ := json.Marshal(geo)

	return ParsedRoute{
		Name:           routeName,
		PointCount:     len(allCoords),
		DistanceKM:     round2(totalKM),
		GeoJSONSummary: string(geoBytes),
	}, nil
}

func hasParent(stack []string, candidates ...string) bool {
	if len(stack) < 2 {
		return false
	}
	parent := stack[len(stack)-2]
	for _, c := range candidates {
		if parent == c {
			return true
		}
	}
	return false
}

func parseCoordinateTuples(raw string) []Coord {
	fields := strings.Fields(raw)
	out := make([]Coord, 0, len(fields))
	for _, f := range fields {
		parts := strings.Split(strings.TrimSpace(f), ",")
		if len(parts) < 2 {
			continue
		}
		lon, err1 := strconv.ParseFloat(parts[0], 64)
		lat, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			continue
		}
		out = append(out, Coord{lon, lat})
	}
	return out
}

func decimateCoords(pts []Coord, maxPoints int) []Coord {
	if len(pts) <= maxPoints || maxPoints < 2 {
		return pts
	}
	out := make([]Coord, 0, maxPoints)
	step := float64(len(pts)-1) / float64(maxPoints-1)
	for i := 0; i < maxPoints-1; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(pts) {
			idx = len(pts) - 1
		}
		out = append(out, pts[idx])
	}
	out = append(out, pts[len(pts)-1])
	return out
}

func haversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKM = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180.0)*math.Cos(lat2*math.Pi/180.0)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKM * c
}

// ComputeLinkBudget calculates optical attenuation for 1310nm or 1550nm routes.
func ComputeLinkBudget(in LinkBudgetInput) (LinkBudgetResult, error) {
	if in.DistanceKM < 0 {
		return LinkBudgetResult{}, errors.New("distance_km must be >= 0")
	}
	wl := in.WavelengthNM
	if wl == 0 {
		wl = 1310
	}
	var dbPerKM float64
	switch wl {
	case 1310:
		dbPerKM = 0.35
	case 1550:
		dbPerKM = 0.22
	default:
		return LinkBudgetResult{}, errors.New("wavelength_nm must be 1310 or 1550")
	}

	ratioKey := strings.TrimSpace(strings.ToLower(in.SplitterRatio))
	splitterLoss, ok := splitterLossMap[ratioKey]
	if !ok {
		return LinkBudgetResult{}, fmt.Errorf("unsupported splitter_ratio %q", in.SplitterRatio)
	}
	if ratioKey == "" {
		ratioKey = "none"
	}

	splices := max(1, int(in.DistanceKM/2.5))
	if in.SpliceCount != nil {
		if *in.SpliceCount < 0 {
			return LinkBudgetResult{}, errors.New("splice_count must be >= 0")
		}
		splices = *in.SpliceCount
	}

	connectors := 2
	if in.ConnectorCount != nil {
		if *in.ConnectorCount < 0 {
			return LinkBudgetResult{}, errors.New("connector_count must be >= 0")
		}
		connectors = *in.ConnectorCount
	}

	fiberLoss := in.DistanceKM * dbPerKM
	spliceLoss := float64(splices) * 0.10
	connLoss := float64(connectors) * 0.25
	totalLoss := fiberLoss + spliceLoss + connLoss + splitterLoss

	sopStatus := "NORMAL"
	if totalLoss > 28.0 {
		sopStatus = "CRITICAL"
	} else if totalLoss > 24.0 {
		sopStatus = "WARNING"
	}

	return LinkBudgetResult{
		WavelengthNM:  wl,
		DistanceKM:    round2(in.DistanceKM),
		FiberLossDB:   round2(fiberLoss),
		SpliceCount:   splices,
		SpliceLossDB:  round2(spliceLoss),
		ConnectorCnt:  connectors,
		ConnectorLoss: round2(connLoss),
		SplitterRatio: ratioKey,
		SplitterLoss:  round2(splitterLoss),
		TotalLossDB:   round2(totalLoss),
		SOPStatus:     sopStatus,
	}, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
