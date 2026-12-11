package compile

import (
	"path/filepath"
	"testing"
)

// The hotel's slice specs each carry the pattern the modelling tools derived. Classify must
// agree with every one, without reading them.
func TestClassifiesEveryHotelSliceAsItsSpecDoes(t *testing.T) {
	want := map[string]string{
		"register": "Command", "add_room": "Command", "book_room": "Command", "ready_room": "Command",
		"check_in": "Command", "check_out": "Command",
		"view_room_inventory": "View", "track_booking_window": "View", "track_availability_horizon": "View",
		"view_room_availability": "View", "view_cleaning_schedule": "View", "view_booking_lookup": "View",
		"track_guest_presence": "View", "track_folio": "View", "view_sales_report": "View",
		"roll_availability": "Automation", "check_out_automation": "Automation", "settle_folio": "Automation",
		"send_folio":            "Automation",
		"extend_booking_window": "Translation (abbreviated)", "hotel_proximity_translator": "Translation (abbreviated)",
	}
	m, _ := Load(filepath.Join("..", "..", "testdata", "hotel", "blueprint_dsl_dcb.md"))
	for _, s := range m.Slices {
		got := s.Pattern
		if s.Abbreviated {
			got += " (abbreviated)"
		}
		if got != want[s.ID] {
			t.Errorf("%s: %s, want %s", s.ID, got, want[s.ID])
		}
	}
}
