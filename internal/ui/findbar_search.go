package ui

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"math"
)

type findPhase uint8

const (
	findReady findPhase = iota
	findPending
	findSlow
	findCancelled
)

type FindBarSearch struct {
	FindResults
	Current             int
	Options             SearchOptions
	OnSearch            func(string, SearchOptions, func(FindResults, bool))
	OnCancel            func()
	OnNavigate          func(FindMatch)
	OnPreview           func(FindMatch)
	OnActive            func(int)
	SearchTargetChanged func() bool
	actions             [3]widgets.InputAction
	query               func() string
	phase               findPhase
	steps               int
	navigationVersion   uint64
}

func (s *FindBarSearch) Query() string     { return s.query() }
func (s *FindBarSearch) CurrentMatch() int { return s.Current }

func (s *FindBarSearch) ShowCancel() {
	if s.phase == findPending {
		s.phase = findSlow
	}
}

func (s *FindBarSearch) cancel() {
	if s.phase == findSlow && s.OnCancel != nil {
		s.OnCancel()
		s.phase = findCancelled
		s.steps = 0
	}
}

func (s *FindBarSearch) run(first, complete func()) {
	if s.OnSearch == nil {
		return
	}
	s.phase = findPending
	s.FindResults = FindResults{}
	s.steps = 0
	s.OnSearch(s.Query(), s.Options, func(result FindResults, done bool) {
		hadMatches := len(s.Matches) > 0
		s.FindResults = result
		if done {
			s.phase = findReady
			if s.steps == 0 {
				s.Current = max(min(s.Current, len(s.Matches)-1), 0)
			}
		}
		if s.OnActive != nil && s.Current < len(s.Matches) {
			s.OnActive(s.Current)
		}
		if len(s.Matches) == 0 {
			return
		}
		if !hadMatches && first != nil {
			first()
		}
		if s.steps != 0 {
			s.movePending()
		}
		if done && complete != nil {
			complete()
		}
	})
}

func (s *FindBarSearch) search() {
	navigate := s.OnPreview
	if navigate == nil {
		navigate = s.OnNavigate
	}
	s.run(func() {
		if navigate != nil && s.Current < len(s.Matches) {
			navigate(s.Matches[s.Current])
		}
	}, nil)
}

func (s *FindBarSearch) Refresh() {
	if s.Query() != "" {
		s.run(nil, nil)
	}
}

func (s *FindBarSearch) RefreshNearLine(line int) {
	if s.Query() == "" {
		return
	}
	s.Current = 0
	navigation := s.navigationVersion
	s.run(nil, func() {
		if navigation != s.navigationVersion || len(s.Matches) == 0 {
			return
		}
		nearest, distance := 0, math.MaxInt
		for i, match := range s.Matches {
			delta := match.Line - line
			if delta < 0 {
				delta = -delta
			}
			if delta < distance {
				nearest, distance = i, delta
			}
		}
		s.Current = nearest
		if s.OnActive != nil {
			s.OnActive(nearest)
		}
		s.navigate()
	})
}

func (s *FindBarSearch) NavigateMatch(delta int) {
	s.navigationVersion++
	if s.phase == findCancelled && len(s.Matches) == 0 {
		s.Current = 0
		s.search()
		return
	}
	if s.SearchTargetChanged != nil && s.SearchTargetChanged() {
		s.Refresh()
	}
	s.steps += delta
	s.movePending()
}

func (s *FindBarSearch) movePending() {
	current, steps := s.Current, s.steps
	s.Current, s.steps = advanceFind(current, steps, len(s.Matches), s.phase != findPending && s.phase != findSlow)
	if s.steps != steps || s.Current != current {
		s.navigate()
	}
}

func (s *FindBarSearch) navigate() {
	if s.OnNavigate != nil && len(s.Matches) > 0 {
		s.OnNavigate(s.Matches[s.Current])
	}
}

func (s *FindBarSearch) initInput(input *widgets.InputWidget) {
	s.query = input.Text
	input.Config.OnChange = func(string) {
		s.Current = 0
		s.search()
	}
	s.actions = [3]widgets.InputAction{
		{OnClick: s.cancel},
		{Label: "Aa", OnClick: func() {
			s.Options.CaseSensitive = !s.Options.CaseSensitive
			s.Current = 0
			s.search()
		}},
		{Label: ".*", OnClick: func() {
			s.Options.UseRegex = !s.Options.UseRegex
			s.Current = 0
			s.search()
		}},
	}
	s.syncActions(input)
}

func (s *FindBarSearch) syncActions(input *widgets.InputWidget) {
	s.actions[1].Active = s.Options.CaseSensitive
	s.actions[2].Active = s.Options.UseRegex
	input.Actions = s.actions[1:]
	if s.phase == findSlow {
		s.actions[0].Label = string(icons.Rune(icons.DebugStop))
		input.Actions = s.actions[:]
	}
}
