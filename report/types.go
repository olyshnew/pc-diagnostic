package report

type Row struct {
	Label string
	Value string
}

type Section struct {
	Title string
	Rows  []Row
}

type Report struct {
	Title    string
	Date     string
	Sections []Section
}
