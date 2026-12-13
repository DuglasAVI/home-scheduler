package calendar

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

type Store interface {
	UpdateMemberCalendar(ctx context.Context, familyID, userID, calendarID int64, patch CalendarPatch) error
	MemberCalendars(ctx context.Context, familyID int64) ([]MemberCalendar, error)
	CreateMemberCalendar(ctx context.Context, familyID, userID int64, name, color string) (MemberCalendar, error)
	FamiliesByUser(ctx context.Context, userID int64) ([]Family, error)
	FamilyForUser(ctx context.Context, familyID, userID int64) (Family, error)
	CreateFamily(ctx context.Context, userID int64, name, timezone string) (Family, error)
	CreateInvite(ctx context.Context, familyID, userID int64) (string, error)
	JoinFamily(ctx context.Context, userID int64, code string) (Family, error)
	ListEntries(ctx context.Context, familyID int64, from, to string) ([]Entry, error)
	CreateEntry(ctx context.Context, familyID, userID int64, in EntryInput) (Entry, error)
	UpdateEntry(ctx context.Context, familyID, entryID, userID int64, in EntryInput) (Entry, error)
	DeleteEntry(ctx context.Context, familyID, entryID, userID int64, version int, occurrence string) error
	EntryHistory(ctx context.Context, familyID, entryID int64) ([]Revision, error)
	UpdateFamily(ctx context.Context, familyID int64, name, timezone, background, color string) (Family, error)
}

type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Families(ctx context.Context, userID int64) ([]Family, error) {
	return s.store.FamiliesByUser(ctx, userID)
}

func (s *Service) Family(ctx context.Context, familyID, userID int64) (Family, error) {
	return s.store.FamilyForUser(ctx, familyID, userID)
}

func (s *Service) CreateFamily(ctx context.Context, userID int64, name, timezone string) (Family, error) {
	name = strings.TrimSpace(name)
	if timezone == "" {
		timezone = "Europe/Moscow"
	}
	if err := ValidateFamily(name, timezone, "metal"); err != nil {
		return Family{}, err
	}
	return s.store.CreateFamily(ctx, userID, name, timezone)
}

func (s *Service) Invite(ctx context.Context, familyID, userID int64) (string, error) {
	if _, err := s.store.FamilyForUser(ctx, familyID, userID); err != nil {
		return "", err
	}
	return s.store.CreateInvite(ctx, familyID, userID)
}

func (s *Service) Join(ctx context.Context, userID int64, code string) (Family, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) < 8 || len(code) > 32 {
		return Family{}, ErrValidation
	}
	return s.store.JoinFamily(ctx, userID, code)
}

func (s *Service) Entries(ctx context.Context, familyID, userID int64, from, to string) ([]Entry, error) {
	if _, err := s.store.FamilyForUser(ctx, familyID, userID); err != nil {
		return nil, err
	}
	if _, err := timeParseDate(from); err != nil {
		return nil, ErrValidation
	}
	if _, err := timeParseDate(to); err != nil {
		return nil, ErrValidation
	}
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, to)
	if end.Before(start) || end.Sub(start) > 366*24*time.Hour {
		return nil, ErrValidation
	}
	return s.store.ListEntries(ctx, familyID, from, to)
}

func (s *Service) CreateEntry(ctx context.Context, familyID, userID int64, in EntryInput) (Entry, error) {
	if _, err := s.store.FamilyForUser(ctx, familyID, userID); err != nil {
		return Entry{}, err
	}
	if err := ValidateEntry(&in); err != nil {
		return Entry{}, err
	}
	return s.store.CreateEntry(ctx, familyID, userID, in)
}

func (s *Service) UpdateEntry(ctx context.Context, familyID, entryID, userID int64, in EntryInput) (Entry, error) {
	if _, err := s.store.FamilyForUser(ctx, familyID, userID); err != nil {
		return Entry{}, err
	}
	if in.Version < 1 {
		return Entry{}, ErrConflict
	}
	if err := ValidateEntry(&in); err != nil {
		return Entry{}, err
	}
	return s.store.UpdateEntry(ctx, familyID, entryID, userID, in)
}

func (s *Service) DeleteEntry(ctx context.Context, familyID, entryID, userID int64, version int, occurrence string) error {
	if _, err := s.store.FamilyForUser(ctx, familyID, userID); err != nil {
		return err
	}
	return s.store.DeleteEntry(ctx, familyID, entryID, userID, version, occurrence)
}

func (s *Service) History(ctx context.Context, familyID, entryID, userID int64) ([]Revision, error) {
	if _, err := s.store.FamilyForUser(ctx, familyID, userID); err != nil {
		return nil, err
	}
	return s.store.EntryHistory(ctx, familyID, entryID)
}

func (s *Service) UpdateFamily(ctx context.Context, familyID, userID int64, name, timezone, background, color string) (Family, error) {
	f, err := s.Family(ctx, familyID, userID)
	if err != nil {
		return Family{}, err
	}
	if err := ValidateFamily(name, timezone, background); err != nil {
		return Family{}, err
	}
	if color != "" && !colorPattern.MatchString(color) {
		return Family{}, ErrValidation
	}
	updated, err := s.store.UpdateFamily(ctx, familyID, name, timezone, background, color)
	updated.Role = f.Role
	return updated, err
}

func timeParseDate(value string) (any, error) {
	return time.Parse("2006-01-02", value)
}

func (s *Service) MemberCalendars(ctx context.Context, familyID, userID int64) ([]MemberCalendar, error) {
	if _, err := s.Family(ctx, familyID, userID); err != nil {
		return nil, err
	}
	return s.store.MemberCalendars(ctx, familyID)
}

func (s *Service) CreateMemberCalendar(ctx context.Context, familyID, userID int64, name, color string) (MemberCalendar, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return MemberCalendar{}, ErrValidation
	}
	if color == "" {
		color = "#aadcff"
	}
	if !colorPattern.MatchString(color) {
		return MemberCalendar{}, ErrValidation
	}
	if err := s.checkCalendarName(ctx, familyID, userID, 0, name); err != nil {
		return MemberCalendar{}, err
	}
	return s.store.CreateMemberCalendar(ctx, familyID, userID, name, color)
}

// PostgreSQL lower() can leave Cyrillic unchanged under the C locale.
func (s *Service) checkCalendarName(ctx context.Context, familyID, userID, calendarID int64, name string) error {
	family, err := s.Family(ctx, familyID, userID)
	if err != nil {
		return err
	}
	calendars, err := s.store.MemberCalendars(ctx, familyID)
	if err != nil {
		return err
	}
	owner := userID
	if calendarID != 0 {
		owner = 0
		for _, c := range calendars {
			if c.ID == calendarID {
				owner = c.OwnerID
				break
			}
		}
		if owner == 0 || (owner != userID && family.Role != "owner") {
			return ErrNotFound
		}
	}
	for _, c := range calendars {
		if c.OwnerID == owner && c.ID != calendarID && strings.EqualFold(name, c.Name) {
			return ErrValidation
		}
	}
	return nil
}

type CalendarPatch struct {
	Name  *string `json:"name"`
	Color *string `json:"color"`
	State *string `json:"state"`
}

func (s *Service) UpdateMemberCalendar(ctx context.Context, familyID, userID, calendarID int64, patch CalendarPatch) error {
	if patch == (CalendarPatch{}) {
		return ErrValidation
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" || utf8.RuneCountInString(name) > 60 {
			return ErrValidation
		}
		if err := s.checkCalendarName(ctx, familyID, userID, calendarID, name); err != nil {
			return err
		}
		patch.Name = &name
	}
	if patch.Color != nil && !colorPattern.MatchString(*patch.Color) {
		return ErrValidation
	}
	if patch.State != nil {
		switch *patch.State {
		case "active", "archived", "deleted":
		default:
			return ErrValidation
		}
	}
	return s.store.UpdateMemberCalendar(ctx, familyID, userID, calendarID, patch)
}
