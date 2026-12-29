package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/kml"
)

type kmlRouteDTO struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	WavelengthNM   int     `json:"wavelength_nm"`
	DistanceKM     float64 `json:"distance_km"`
	TotalLossDB    float64 `json:"total_loss_db"`
	GeoJSONSummary string  `json:"geojson_summary,omitempty"`
	CreatedAt      string  `json:"created_at"`
}

func (s *Server) handleUploadKMLRoute(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())

	// Allow tiny multipart header overhead above the strict 5 MB file limit.
	r.Body = http.MaxBytesReader(w, r.Body, kml.MaxUploadBytes+(64<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) || strings.Contains(strings.ToLower(err.Error()), "too large") {
			writeError(w, http.StatusRequestEntityTooLarge, "upload exceeds 5 MB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file field is required")
		return
	}
	defer file.Close()

	if header.Size > kml.MaxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "kml/kmz file exceeds 5 MB limit")
		return
	}

	parsed, err := kml.ReadAndParse(file, header.Filename, kml.MaxUploadBytes)
	if err != nil {
		switch {
		case errors.Is(err, kml.ErrTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "kml/kmz file exceeds 5 MB limit")
		case errors.Is(err, kml.ErrInvalidKML):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusBadRequest, "failed to parse kml/kmz")
		}
		return
	}

	wl := 1310
	if rawWL := strings.TrimSpace(r.FormValue("wavelength_nm")); rawWL != "" {
		v, convErr := strconv.Atoi(rawWL)
		if convErr != nil {
			writeError(w, http.StatusBadRequest, "invalid wavelength_nm")
			return
		}
		wl = v
	}

	var splicePtr, connPtr *int
	if rawSP := strings.TrimSpace(r.FormValue("splice_count")); rawSP != "" {
		v, convErr := strconv.Atoi(rawSP)
		if convErr != nil {
			writeError(w, http.StatusBadRequest, "invalid splice_count")
			return
		}
		splicePtr = &v
	}
	if rawCN := strings.TrimSpace(r.FormValue("connector_count")); rawCN != "" {
		v, convErr := strconv.Atoi(rawCN)
		if convErr != nil {
			writeError(w, http.StatusBadRequest, "invalid connector_count")
			return
		}
		connPtr = &v
	}

	budget, err := kml.ComputeLinkBudget(kml.LinkBudgetInput{
		DistanceKM:     parsed.DistanceKM,
		WavelengthNM:   wl,
		SpliceCount:    splicePtr,
		ConnectorCount: connPtr,
		SplitterRatio:  r.FormValue("splitter_ratio"),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	routeName := strings.TrimSpace(r.FormValue("name"))
	if routeName == "" {
		routeName = parsed.Name
	}
	if routeName == "" {
		routeName = header.Filename
	}

	id := auth.NewID("kml")
	now := time.Now().UTC().Format(time.RFC3339)
	err = s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO kml_routes (id, tenant_id, name, wavelength_nm, distance_km, total_loss_db, geojson_summary, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, id, claims.TenantID, routeName, budget.WavelengthNM, budget.DistanceKM, budget.TotalLossDB, parsed.GeoJSONSummary, now); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, auditEntry(r, "kml_route.uploaded", "kml_route", id, map[string]any{"name": routeName}))
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "save kml route failed")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"route": kmlRouteDTO{
			ID:             id,
			Name:           routeName,
			WavelengthNM:   budget.WavelengthNM,
			DistanceKM:     budget.DistanceKM,
			TotalLossDB:    budget.TotalLossDB,
			GeoJSONSummary: parsed.GeoJSONSummary,
			CreatedAt:      now,
		},
		"link_budget": budget,
	})
}

func (s *Server) handleListKMLRoutes(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	limit := parseIntQuery(r, "limit", 50, 1, 200)
	offset := parseIntQuery(r, "offset", 0, 0, 1000000)

	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, wavelength_nm, distance_km, total_loss_db, created_at
		FROM kml_routes
		WHERE tenant_id = ?
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, claims.TenantID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query kml routes failed")
		return
	}
	defer rows.Close()

	out := make([]kmlRouteDTO, 0)
	for rows.Next() {
		var rt kmlRouteDTO
		if err := rows.Scan(&rt.ID, &rt.Name, &rt.WavelengthNM, &rt.DistanceKM, &rt.TotalLossDB, &rt.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "scan kml route failed")
			return
		}
		out = append(out, rt)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset})
}

func (s *Server) handleGetKMLRoute(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing route id")
		return
	}

	var rt kmlRouteDTO
	err := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT id, name, wavelength_nm, distance_km, total_loss_db, geojson_summary, created_at
		FROM kml_routes
		WHERE id = ? AND tenant_id = ?
	`, id, claims.TenantID).Scan(&rt.ID, &rt.Name, &rt.WavelengthNM, &rt.DistanceKM, &rt.TotalLossDB, &rt.GeoJSONSummary, &rt.CreatedAt)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "kml route not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "lookup kml route failed")
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

func (s *Server) handleComputeLinkBudget(w http.ResponseWriter, r *http.Request) {
	var req kml.LinkBudgetInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	res, err := kml.ComputeLinkBudget(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
