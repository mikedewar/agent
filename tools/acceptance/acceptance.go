// Package acceptance holds the acceptance-matrix parser and checker
// used by CI to prove every design-doc criterion maps to real tests.
// Stub only — real implementation lands in the GREEN commit.
package acceptance

type Status string

const (
	StatusPending    Status = "pending"
	StatusInProgress Status = "in-progress"
	StatusPassing    Status = "passing"
	StatusFailing    Status = "failing"
)

type Row struct {
	ID        string
	Section   string
	Criterion string
	Tests     []string
	Level     string
	Issue     string
	Status    Status
}

type Matrix struct {
	Rows []Row
}

type TestResult struct {
	Name string
	Pass bool
}

type Results struct {
	L0L1     map[string]TestResult
	Recorded map[string]map[string]TestResult
}

type Reason string

const (
	ReasonMissing Reason = "missing"
	ReasonFailed  Reason = "failed"
)

type Issue struct {
	RowID  string
	Test   string
	Reason Reason
}

type Report struct {
	OK     bool
	Issues []Issue
}

type DesignDocCriterion struct {
	Section string
	Text    string
}

func ParseMatrix(string) (Matrix, error)                { panic("not implemented") }
func Check(Matrix, Results) Report                      { panic("not implemented") }
func LoadJSONResults(string) (map[string]TestResult, error) {
	panic("not implemented")
}
func ExtractDesignDocCriteria(string) ([]DesignDocCriterion, error) {
	panic("not implemented")
}
