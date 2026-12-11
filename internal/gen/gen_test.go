package gen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howarddierking/event-model-binding-axon/internal/compile"
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

func TestNames(t *testing.T) {
	cases := []struct{ in, pascal, camel string }{
		{"Guest Arrived at Hotel", "GuestArrivedAtHotel", "guestArrivedAtHotel"},
		{"Check-in", "CheckIn", "checkIn"},
		{"check_out", "CheckOut", "checkOut"},
		{"addRoom", "AddRoom", "addRoom"},
		{"Registered", "Registered", "registered"},
	}
	for _, c := range cases {
		if got := pascal(c.in); got != c.pascal {
			t.Errorf("pascal(%q) = %q, want %q", c.in, got, c.pascal)
		}
		if got := camel(c.in); got != c.camel {
			t.Errorf("camel(%q) = %q, want %q", c.in, got, c.camel)
		}
	}
	if got := constant("roomNumber"); got != "ROOM_NUMBER" {
		t.Errorf("constant = %q", got)
	}
	if got := slicePackage("view_room_availability"); got != "viewroomavailability" {
		t.Errorf("slicePackage = %q", got)
	}
}

func hotel(t *testing.T) Generated {
	t.Helper()
	m, diags := compile.Load(filepath.Join("..", "..", "testdata", "hotel", "blueprint_dsl_dcb.md"))
	if diags.HasErrors() {
		t.Fatalf("hotel model: %v", diags.Sorted())
	}
	files, err := Generate(m, Options{Package: "com.hotel.core", Namespace: "hotel", Source: "model.md"})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func generated(t *testing.T, files Generated, path string) string {
	t.Helper()
	text, ok := files[filepath.FromSlash(path)]
	if !ok {
		t.Fatalf("%s was not generated", path)
	}
	return text
}

// mustContain fails for each snippet missing from text. Snippets are compared with runs of
// whitespace collapsed, so they needn't repeat the file's indentation.
func mustContain(t *testing.T, name, text string, snippets ...string) {
	t.Helper()
	flat := strings.Join(strings.Fields(text), " ")
	for _, s := range snippets {
		if !strings.Contains(flat, strings.Join(strings.Fields(s), " ")) {
			t.Errorf("%s lacks %q", name, s)
		}
	}
}

func TestGeneratesEveryShapeTheHotelModelFixes(t *testing.T) {
	files := hotel(t)
	// 13 events, 1 tag vocabulary, 12 commands x 3, 2 external events, 9 read models, 2 services.
	if len(files) != 13+1+36+2+9+2 {
		t.Errorf("generated %d files", len(files))
	}
	for path, text := range files {
		if !strings.HasPrefix(text, Header) {
			t.Errorf("%s lacks the header", path)
		}
	}
}

func TestAnEventKeepsItsStoredNameAndTags(t *testing.T) {
	text := generated(t, hotel(t), "com/hotel/core/events/GuestArrivedAtHotel.java")
	mustContain(t, "GuestArrivedAtHotel", text,
		`@Event(namespace = GuestArrivedAtHotel.NAMESPACE, name = GuestArrivedAtHotel.NAME)`,
		`@EventTag(key = HotelTags.EMAIL) String email,`,
		`Instant arrivedAt`,
		`public static final String NAMESPACE = "hotel";`,
		`public static final String NAME = "GuestArrivedAtHotel";`,
		`import java.time.Instant;`)
}

func TestACommandIsTotalAndSelectsItsBoundary(t *testing.T) {
	text := generated(t, hotel(t), "com/hotel/core/bookroom/BookRoom.java")
	mustContain(t, "BookRoom", text,
		`public record BookRoom(String email, int roomNumber, LocalDate checkIn, LocalDate checkOut, String cardToken)`,
		`email = Require.text(email, "email");`,
		`checkIn = Require.present(checkIn, "checkIn");`,
		`@TargetEntityId private BookRoomKey boundaryKey() { return new BookRoomKey(roomNumber, email); }`)
	if strings.Contains(text, `Require.present(roomNumber`) {
		t.Error("an int can't be null, so it needs no guard")
	}
	mustContain(t, "BookRoomKey", generated(t, hotel(t), "com/hotel/core/bookroom/BookRoomKey.java"),
		`public record BookRoomKey(int roomNumber, String email)`)
}

func TestABoundaryIsTheModelsReadsClauses(t *testing.T) {
	text := generated(t, hotel(t), "com/hotel/core/bookroom/BookRoomBoundary.java")
	mustContain(t, "BookRoomBoundary", text,
		`@EventSourcedEntity public final class BookRoomBoundary`,
		`return EventCriteria.either(
			EventCriteria .havingTags(Tag.of(HotelTags.ROOM_NUMBER, String.valueOf(key.roomNumber())))
				.andBeingOneOfTypes(RoomAdded.TYPE, RoomBooked.TYPE, CheckedOut.TYPE),
			EventCriteria .havingTags(Tag.of(HotelTags.EMAIL, String.valueOf(key.email())))
				.andBeingOneOfTypes(Registered.TYPE));`,
		`@EventSourcingHandler void on(RoomBooked event) { events.add(event); roomBooked.add(event); }`,
		`public List<RoomBooked> roomBooked()`,
		`public static BookRoomBoundary orEmpty(@Nullable BookRoomBoundary boundary)`,
		`return EventSourcedEntityModule.autodetected(BookRoomKey.class, BookRoomBoundary.class);`)

	single := generated(t, hotel(t), "com/hotel/core/checkout/CheckOutBoundary.java")
	if strings.Contains(single, "either") {
		t.Error("a one-branch boundary needs no either")
	}
}

func TestReadModelsAndExternalEventsGoWithTheirSlice(t *testing.T) {
	files := hotel(t)
	mustContain(t, "FolioRow", generated(t, files, "com/hotel/core/trackfolio/FolioRow.java"),
		`public record FolioRow(UUID bookingId, String email`)
	mustContain(t, "SalesReport", generated(t, files, "com/hotel/core/viewsalesreport/SalesReport.java"),
		`public record SalesReport(BigDecimal totalRevenue, int transactionCount, BigDecimal averageBookingValue)`)
	mustContain(t, "PositionUpdated", generated(t, files, "com/hotel/core/hotelproximitytranslator/PositionUpdated.java"),
		`public record PositionUpdated(String email, double latitude, double longitude, Instant timestamp)`,
		`email = Require.text(email, "email");`,
		`timestamp = Require.present(timestamp, "timestamp");`)
}

func TestAServiceGathersItsCallsAndLeavesOutTheBrowsers(t *testing.T) {
	text := generated(t, hotel(t), "com/hotel/core/services/PaymentGateway.java")
	mustContain(t, "PaymentGateway", text,
		`AuthorizeHold.Reply authorizeHold(AuthorizeHold request);`,
		`CaptureHold.Reply captureHold(CaptureHold request);`,
		`record AuthorizeHold(String cardToken, BigDecimal amount) { public AuthorizeHold { cardToken = Require.text(cardToken, "cardToken");`,
		`public record Reply(boolean approved, @Nullable String authorizationId, @Nullable String declineReason)`)
	if strings.Contains(text, "TokenizeCard") {
		t.Error("Tokenize Card is called by the browser, not the server")
	}
}

func TestACommandInNoSliceIsAnError(t *testing.T) {
	m := &model.Model{Elements: []model.Element{{ID: "lonely", Kind: model.KindCommand, Label: "Lonely"}}}
	if _, err := Generate(m, Options{Package: "p", Namespace: "n"}); err == nil || !strings.Contains(err.Error(), "command lonely") {
		t.Errorf("err = %v", err)
	}
}

func TestWriteReplacesOnlyItsOwnFiles(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "p", "Stale.java")
	os.MkdirAll(filepath.Dir(stale), 0o755)
	os.WriteFile(stale, []byte(Header+" earlier\n"), 0o644)

	files := Generated{filepath.Join("p", "A.java"): Header + " now\nclass A {}\n"}
	written, removed, err := Write(dir, files)
	if err != nil || written != 1 || removed != 1 {
		t.Fatalf("written %d, removed %d, err %v", written, removed, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("the stale generated file is still there")
	}

	// A second run with the same output touches nothing.
	if written, removed, _ := Write(dir, files); written != 0 || removed != 0 {
		t.Errorf("unchanged run wrote %d, removed %d", written, removed)
	}

	// A hand-written file in the generated root stops the run, and nothing is deleted.
	mine := filepath.Join(dir, "p", "Mine.java")
	os.WriteFile(mine, []byte("class Mine {}\n"), 0o644)
	if _, _, err := Write(dir, Generated{}); err == nil || !strings.Contains(err.Error(), "emb didn't write it") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "p", "A.java")); err != nil {
		t.Error("a refused run deleted a file")
	}
}

func TestWriteIntoAMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-yet")
	if _, _, err := Write(dir, Generated{"A.java": Header + "\n"}); err != nil {
		t.Fatal(err)
	}
}
