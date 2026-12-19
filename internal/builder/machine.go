package builder

// machine is a Project's Status as a state machine: the declared options are
// its states, in their order. Rows are those of the grid it is laid out in,
// its name taking the first.
type machine struct {
	Project, Field, Href string
	Rows                 int
	States               []mstate
}

// mstate is one Status, in the grid row it is drawn on.
type mstate struct {
	Name, Description, Tone string
	Row                     int
}

// tones are the site's colours for those GitHub offers an option.
var tones = map[string]string{
	"GRAY": "gray", "BLUE": "blue", "GREEN": "green", "YELLOW": "amber",
	"ORANGE": "orange", "RED": "red", "PINK": "pink", "PURPLE": "purple",
}

// machines draws the Status of every declared Project that has one.
func (r *renderer) machines() []machine {
	if r.decl == nil {
		return nil
	}
	var out []machine
	for _, p := range r.decl.Projects {
		f, ok := p.Status()
		if !ok {
			continue
		}
		m := machine{Project: p.Name, Field: f.Name, Href: r.source.file(p.File), Rows: 1 + len(f.Options)}
		for i, o := range f.Options {
			tone := tones[o.Color]
			if tone == "" {
				tone = "gray"
			}
			m.States = append(m.States, mstate{Name: o.Name, Description: o.Description, Tone: tone, Row: i + 2})
		}
		out = append(out, m)
	}
	return out
}
