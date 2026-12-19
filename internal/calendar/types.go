package calendar

import "encoding/json"

type Family struct {
	Color      string `json:"color"`
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Timezone   string `json:"timezone"`
	Background string `json:"background"`
	Role       string `json:"role"`
}

type Member struct {
	UserID   int64  `json:"userId"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Color    string `json:"color"`
}

type MemberCalendar struct {
	State   string `json:"state"`
	Color   string `json:"color"`
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	OwnerID int64  `json:"ownerId"`
	Owner   string `json:"owner"`
}

type Entry struct {
	Schedule
	SeriesStart string   `json:"seriesStart,omitempty"`
	SeriesEnd   string   `json:"seriesEnd,omitempty"`
	Excluded    []string `json:"-"`
	ID          int64    `json:"id"`
	FamilyID    int64    `json:"familyId"`
	Title       string   `json:"title"`
	Notes       string   `json:"notes"`
	CalendarID  int64    `json:"calendarId"`
	EndDate     string   `json:"endDate"`
	EntryDate   string   `json:"entryDate"`
	StartTime   string   `json:"startTime"`
	Kind        string   `json:"kind"`

	Color     string `json:"color"`
	Version   int    `json:"version"`
	CreatedBy string `json:"createdBy"`
	UpdatedBy string `json:"updatedBy"`
	UpdatedAt string `json:"updatedAt"`
}

type EntryInput struct {
	Schedule
	DeletedOccurrences []string `json:"deletedOccurrences,omitempty"`
	Occurrence         string   `json:"occurrence,omitempty"`
	Title              string   `json:"title"`
	Notes              string   `json:"notes"`
	CalendarID         int64    `json:"calendarId"`
	EndDate            string   `json:"endDate"`
	EntryDate          string   `json:"entryDate"`
	StartTime          string   `json:"startTime"`
	Kind               string   `json:"kind"`

	Color   string `json:"color"`
	Version int    `json:"version"`
}

type Revision struct {
	ID        int64           `json:"id"`
	Action    string          `json:"action"`
	Actor     string          `json:"actor"`
	CreatedAt string          `json:"createdAt"`
	OldData   json.RawMessage `json:"oldData,omitempty"`
	NewData   json.RawMessage `json:"newData,omitempty"`
}

type TelegramSettings struct {
	ID              int64  `json:"id"`
	ChatID          int64  `json:"chatId"`
	Title           string `json:"title"`
	DailyEnabled    bool   `json:"dailyEnabled"`
	DailyTime       string `json:"dailyTime"`
	WeeklyEnabled   bool   `json:"weeklyEnabled"`
	WeeklyTime      string `json:"weeklyTime"`
	Timezone        string `json:"timezone"`
	IncludePersonal bool   `json:"includePersonal"`
	SkipEmpty       bool   `json:"skipEmpty"`
}
