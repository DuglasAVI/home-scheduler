package calendar

import "testing"

func validInput() EntryInput {
	return EntryInput{Title: "Позвонить бабушке", EntryDate: "2027-01-15", Kind: "reminder", Status: "open", Color: "#fffcc4"}
}

func TestValidateEntry(t *testing.T) {
	input := validInput()
	if err := ValidateEntry(&input); err != nil {
		t.Fatal(err)
	}
	if input.EndDate != input.EntryDate {
		t.Fatal("missing end date should default to start")
	}
	input.StartTime = "18:30"
	if err := ValidateEntry(&input); err != nil {
		t.Fatal(err)
	}
}

func TestValidateEntryRejectsInvalidValues(t *testing.T) {
	cases := []func(*EntryInput){
		func(in *EntryInput) { in.Title = "" },
		func(in *EntryInput) { in.EntryDate = "2027-02-30" },
		func(in *EntryInput) { in.EndDate = "2027-01-14" },
		func(in *EntryInput) { in.EndDate = "2027-02-29" },
		func(in *EntryInput) { in.CalendarID = -1 },
		func(in *EntryInput) { in.StartTime = "25:00" },
		func(in *EntryInput) { in.Kind = "unknown" },
		func(in *EntryInput) { in.Color = "red" },
	}
	for index, mutate := range cases {
		input := validInput()
		mutate(&input)
		if err := ValidateEntry(&input); err == nil {
			t.Fatalf("case %d accepted", index)
		}
	}
}

func TestValidateFamily(t *testing.T) {
	if err := ValidateFamily("Дом", "Europe/Moscow", "metal"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFamily("Дом", "Mars/Olympus", "metal"); err == nil {
		t.Fatal("invalid timezone accepted")
	}
	if err := ValidateFamily("Дом", "Europe/Moscow", "javascript"); err == nil {
		t.Fatal("invalid background accepted")
	}
}
