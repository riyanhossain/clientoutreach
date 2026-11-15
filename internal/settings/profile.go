package settings

import "context"

// OwnerProfile is what drafts may say about the owner: drafts state facts
// only from here and from observations about the lead (architecture §9).
type OwnerProfile struct {
	Name, BusinessName, BusinessAddress, BookingURL string
	Services, Technologies                          []string
	Portfolio                                       []PortfolioItem
	PriceRanges                                     []PriceRange
	Availability                                    string
	ToneExamples                                    []string
}

// PortfolioItem is one piece of the owner's past work.
type PortfolioItem struct{ Title, URL, Summary string }

// PriceRange is what the owner charges for a service, in whole units of
// Currency.
type PriceRange struct {
	Service  string
	From, To int
	Currency string
}

// Missing lists the fields drafting cannot do without that are empty. An empty
// result means the profile is complete enough to draft from.
func (p OwnerProfile) Missing() []string {
	var missing []string
	if p.Name == "" {
		missing = append(missing, "Name")
	}
	if p.BusinessName == "" {
		missing = append(missing, "BusinessName")
	}
	if p.BusinessAddress == "" {
		missing = append(missing, "BusinessAddress")
	}
	if len(p.Services) == 0 {
		missing = append(missing, "Services")
	}
	return missing
}

// Profile returns the owner profile, empty until the owner fills it in.
func (s *Store) Profile(ctx context.Context) (OwnerProfile, error) {
	var p OwnerProfile
	err := s.Get(ctx, "owner_profile", &p)
	return p, err
}

// SetProfile replaces the owner profile.
func (s *Store) SetProfile(ctx context.Context, p OwnerProfile) error {
	return s.Set(ctx, "owner_profile", p)
}
