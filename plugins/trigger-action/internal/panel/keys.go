package panel

import "charm.land/bubbles/v2/key"

type keyMap struct {
	Quit      key.Binding
	Refresh   key.Binding
	Help      key.Binding
	CloseHelp key.Binding
	NextTab   key.Binding
	PrevTab   key.Binding
	Tab1      key.Binding
	Tab2      key.Binding
	Tab3      key.Binding
	Up        key.Binding
	Down      key.Binding
	Home      key.Binding
	End       key.Binding
	PgUp      key.Binding
	PgDn      key.Binding
}

var keys = keyMap{
	Quit:      key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q/ctrl+c", "quit")),
	Refresh:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh snapshot")),
	Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "toggle help")),
	CloseHelp: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close help")),
	NextTab:   key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next tab")),
	PrevTab:   key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous tab")),
	Tab1:      key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "Triggers")),
	Tab2:      key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "Routes")),
	Tab3:      key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "Events")),
	Up:        key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("up/k", "move selection up")),
	Down:      key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("down/j", "move selection down")),
	Home:      key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("home/g", "first item")),
	End:       key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("end/G", "last item")),
	PgUp:      key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "scroll details up")),
	PgDn:      key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdown", "scroll details down")),
}
