package api

// welcomeView is one step of the first run. Back and Next are step numbers,
// 0 for none; Next is also "Skip for now". The lists are what steps 2 to 4
// offer.
type welcomeView struct {
	Title     string            `json:"title"`
	Step      int               `json:"step"`
	Agent     *welcomeAgent     `json:"agent"` // null before step 2 creates it
	Steps     []welcomeStep     `json:"steps"`
	Rules     []string          `json:"rules"`
	Back      int               `json:"back"`
	Next      int               `json:"next"`
	Goals     []welcomeGoal     `json:"goals"`
	Countries []welcomeCountry  `json:"countries"`
	ModelJobs []welcomeModelJob `json:"model_jobs"`
	Ways      []welcomeWay      `json:"ways"`
}

// welcomeAgent is the agent being set up and which connections it has.
type welcomeAgent struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	HasModel     bool   `json:"has_model"`
	HasSender    bool   `json:"has_sender"`
	BudgetMicros int64  `json:"budget_micros"`
}

type welcomeStep struct {
	N     int    `json:"n"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
	Now   bool   `json:"now"`
}

type welcomeGoal struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Note  string `json:"note"`
}

// welcomeCountry is a country the job can target; Chosen is the form's default.
type welcomeCountry struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Chosen bool   `json:"chosen"`
}

// welcomeModelJob is one of step 3's models: the settings' llm_models gets
// the chosen model for each of Tasks.
type welcomeModelJob struct {
	Label string   `json:"label"`
	Note  string   `json:"note"`
	Tasks []string `json:"tasks"`
}

type welcomeWay struct {
	Way           string `json:"way"`
	Title         string `json:"title"`
	Note          string `json:"note"`
	Needs         string `json:"needs"`
	OnConnections bool   `json:"on_connections"` // set up on the Connections screen, not here
}

// jobInput is step 2's form. Answers follow the starting point's questions;
// Budget is in dollars as typed, such as "$1.00".
type jobInput struct {
	Start           string   `json:"start"`
	Name            string   `json:"name"`
	Goal            string   `json:"goal"`
	Answers         []string `json:"answers"`
	IdentityName    string   `json:"identity_name"`
	BusinessName    string   `json:"business_name"`
	BusinessAddress string   `json:"business_address"`
	BookingURL      string   `json:"booking_url"`
	Budget          string   `json:"budget"`
	Countries       []string `json:"countries"`
}
