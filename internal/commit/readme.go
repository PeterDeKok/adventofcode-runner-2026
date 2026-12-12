package commit

import (
	"slices"
)

// Readme is the year's README as a plan finds it: its path (relative to
// the contract's directory) and its content in HEAD and in the working
// tree.
type Readme struct {
	Path   string
	Head   string
	HeadOK bool // HEAD has it
	Work   string
	WorkOK bool // the working tree has it
}

// AttachStats gives every commit of the plan that changes code the README
// whose stats table is computed from that commit's own tree (tables[i] for
// p.Commits[i], markers included; "" for a commit that takes none), when
// that table differs from the README the commit would otherwise leave.
// The README committed is the one the commit would otherwise commit (the
// previous commit's, HEAD's to start with, or the working tree's when the
// commit takes the README itself, as a repo commit with the owner's
// edits does) with only the stats section replaced. measure keeps riding
// the working tree's README (RidesStats). A README that neither HEAD nor
// the commit has is never created. Unticked (exclude), no commit carries
// it, but the tick stays offered. A README whose only change is aoc's
// table is no longer "not included" once a commit carries it: after the
// commits the working tree's README gets the last table (app.MakeCommits).
func AttachStats(p *Plan, f Facts, rd Readme, tables []string, exclude []string) {
	if rd.Path == "" || len(tables) != len(p.Commits) {
		return
	}
	off := slices.Contains(exclude, rd.Path)
	prev, have := rd.Head, rd.HeadOK
	carried := false
	for i := range p.Commits {
		c := &p.Commits[i]
		own := hasFile(c.Files, rd.Path)
		if c.Type == TypeMeasure || tables[i] == "" {
			if own && rd.WorkOK {
				prev, have = rd.Work, true
			}
			continue
		}
		base := prev
		if own {
			if !rd.WorkOK {
				continue // the commit deletes it
			}
			base, have = rd.Work, true
		}
		if !have {
			continue
		}
		if !own && statsOf(base) == tables[i] {
			continue
		}
		content, err := SpliceStats(base, tables[i])
		if err != nil {
			continue
		}
		carried = true
		if off {
			continue
		}
		c.Stats = &StatsFile{Path: rd.Path, Content: content, Table: tables[i]}
		if !own {
			c.Files = append(c.Files, File{Path: rd.Path, Status: "modified"})
			c.Empty = false
		}
		prev, have = content, true
	}
	if !carried {
		return
	}
	if !slices.ContainsFunc(p.Choices, func(ch Choice) bool { return ch.Path == rd.Path }) {
		status := "modified"
		for _, ch := range f.Changes {
			if ch.Path == rd.Path && !ch.Outside {
				status = ch.Status
			}
		}
		p.Choices = append(p.Choices, Choice{Path: rd.Path, Status: status, Repo: true, Stats: true, Excluded: off})
	}
	if !off {
		// Taken by a commit now: not "not included", unless the working
		// tree has edits of its own outside the table.
		p.Others = slices.DeleteFunc(p.Others, func(o Other) bool { return o.Path == rd.Path && f.Stats == rd.Path })
		refuseStaged(p, f)
	}
	p.Fingerprint = fingerprint(p.Commits)
}

// LastTable is the stats section of the last commit that carries the
// README ("" none): what the working tree's README holds after the
// commits.
func LastTable(p Plan) string {
	t := ""
	for _, c := range p.Commits {
		if c.Stats != nil {
			t = c.Stats.Table
		}
	}
	return t
}

func hasFile(fs []File, path string) bool {
	return slices.ContainsFunc(fs, func(f File) bool { return f.Path == path })
}

// statsOf is the stats section of a README, markers included ("" none).
func statsOf(s string) string {
	i, j, ok, err := statsSpan(s)
	if err != nil || !ok {
		return ""
	}
	return s[i:j]
}
