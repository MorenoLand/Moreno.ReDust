package save

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"redust/render"
	"redust/scripts"
)

const progressVersion = 2

// GameProgress is everything a saved game holds.
type GameProgress struct {
	Version      int                                 `json:"version"`
	Set          string                              `json:"set"`
	Camera       *render.NativeCamera                `json:"camera,omitempty"`
	Point        [3]int16                            `json:"point"`
	SetVisible   bool                                `json:"setVisible"`
	Stage        string                              `json:"stage"`
	Flat         int                                 `json:"flat"`
	StageVisible bool                                `json:"stageVisible"`
	Casts        []string                            `json:"casts"`
	Shops        []string                            `json:"shops"`
	Tracks       []string                            `json:"tracks"`
	Theme        string                              `json:"theme,omitempty"`
	Volumes      map[string]uint8                    `json:"volumes,omitempty"`
	Looped       []string                            `json:"loopedSounds,omitempty"`
	Order        []string                            `json:"actorOrder,omitempty"`
	Actors       map[string]scripts.ActorRecordState `json:"scriptActors"`
	Sources      map[string]string                   `json:"actorSources,omitempty"`
	Props        *scripts.ScriptPropsState           `json:"scriptProps"`
	Origins      map[string][2]string                `json:"propSources,omitempty"`
	Loops        *scripts.LoopSchedulerState         `json:"scriptLoops"`
	Globals      []scripts.GlobalVariable            `json:"scriptGlobals"`
	Interval     int32                               `json:"frameInterval"`
	Grab         bool                                `json:"puppetGrab"`
	Base         string                              `json:"puppetBase,omitempty"`
	Frames       int32                               `json:"frames"`
	ActionMask   int                                 `json:"actionFrames"`

	// Owners is where saves of version 1 kept the inventory.
	Owners map[string]string `json:"inventoryOwners,omitempty"`

	// The container's own blocks hold these.
	ContextPages [][]byte `json:"-"`
	PuppetParams [8]int16 `json:"-"`
	KeyAborts    int16    `json:"-"`
	Palette      []byte   `json:"-"`
}

// Current reports a save written with the whole engine state in it.
func (p GameProgress) Current() bool { return p.Version >= progressVersion }

// bootGlobals are the settings the boot script makes before the first day; version 1 saves lack them.
var bootGlobals = []scripts.GlobalVariable{{Name: "threecount", Kind: 4, Int: 1}, {Name: "fourcount", Kind: 4, Int: 1}, {Name: "fivecount", Kind: 4, Int: 1}, {Name: "debugging", Kind: 2}, {Name: "handitem", Kind: 3}, {Name: "isrepeat", Kind: 2}, {Name: "keynorth", Kind: 3, Text: "W"}, {Name: "keyeast", Kind: 3, Text: "D"}, {Name: "keywest", Kind: 3, Text: "A"}}

// bootCopies are the props the shop scripts copy from others when they open, by shop and original.
var bootCopies = map[string][2]string{"dung2": {"house", "dung1"}, "buildrand2": {"house", "buildrand1"}, "buildrand3": {"house", "buildrand1"}, "table2": {"house", "table1"}, "powderkeg2": {"house", "powderkeg1"}, "powderkeg3": {"house", "powderkeg1"}}

// bootActors are the actors the cast scripts copy from others when they open.
var bootActors = map[string]string{"bird2": "bird1", "bird3": "bird1", "bird4": "bird1", "bird5": "bird1", "bounty2": "bounty1", "bounty3": "bounty1", "bounty4": "bounty1", "bounty5": "bounty1", "chicken2": "chicken1", "chicken3": "chicken1", "horse2": "horse1", "horse3": "horse1", "kidgang2": "kidgang1", "kidgang3": "kidgang1", "kidgang4": "kidgang1", "kidgang5": "kidgang1"}

// decodeProgress reads the state record; a version 1 save starts from the files a new game opens.
func decodeProgress(data []byte) (GameProgress, error) {
	state := GameProgress{SetVisible: true, StageVisible: true, Interval: 3, Grab: true, Stage: "DATA/NEW.FLT", Casts: []string{"DATA/GANG.CST", "DATA/EXTRA.CST"}, Shops: []string{"DATA/HOUSE.PRP", "DATA/INVEN.PRP"}, Tracks: []string{"DATA/UNILIB.SND"}}
	if err := json.Unmarshal(data, &state); err != nil {
		return GameProgress{}, err
	}
	if state.Version < 1 || state.Version > progressVersion {
		return GameProgress{}, fmt.Errorf("saved game state version %d is unknown", state.Version)
	}
	if !state.Current() {
		state.Origins, state.Sources = maps.Clone(bootCopies), maps.Clone(bootActors)
		for _, variable := range bootGlobals {
			if !slices.ContainsFunc(state.Globals, func(saved scripts.GlobalVariable) bool { return strings.EqualFold(saved.Name, variable.Name) }) {
				state.Globals = append(state.Globals, variable)
			}
		}
	}
	if state.Loops != nil {
		if err := state.Loops.Validate(); err != nil {
			return GameProgress{}, err
		}
	}
	return state, nil
}
