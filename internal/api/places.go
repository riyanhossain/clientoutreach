package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

type placeFindJSON struct {
	Place   string `json:"place"`
	Country string `json:"country"`
}

// findPlace resolves a town in a country to the area a campaign hunts in,
// as the old form's Find button did. It saves nothing: the screen adds the
// area to the campaign's list, which is saved with the campaign.
func (s *server) findPlace(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx := r.Context()
	var body placeFindJSON
	if err := readJSON(r, &body); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	place := strings.TrimSpace(body.Place)
	if place == "" {
		invalid(w, map[string]string{"place": "Enter a town or city to find."})
		return
	}
	country, ok, err := svc.Settings.Country(ctx, body.Country)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if !ok {
		invalid(w, map[string]string{"country": "Choose the country the place is in."})
		return
	}
	area, err := svc.OSM.ResolveArea(ctx, place, country.Code)
	switch {
	case errors.Is(err, osm.ErrAreaNotFound):
		invalid(w, map[string]string{"place": fmt.Sprintf("No place called %s was found in %s.", place, country.Name)})
	case err != nil:
		slog.WarnContext(ctx, "place search failed", "err", err)
		invalid(w, map[string]string{"place": "The place search did not answer. Try again in a moment."})
	default:
		writeJSON(w, http.StatusOK, area)
	}
}
