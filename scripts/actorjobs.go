package scripts

import (
	"fmt"
	"strings"
)

const (
	StatusNoJobSlot uint16 = 0x07
	jobTargetCustom        = "custom"
)

// ActorJob is one row of the 16-slot walk table: a turn, then a walk along a line or a path.
type ActorJob struct {
	Pause int16
	// Heading is the bearing still to be turned to, or -1 once the actor faces it.
	Heading  int16
	TurnOnly bool
	// Near is set when the actor stood in the open set as the job began.
	Near     bool
	Start    [3]int16
	End      [3]int16
	Distance int
	Progress int
	Path     *NativePathWalk
	Target   string
}

// StartJob replaces the actor's job; a full table is status 7.
func (t *ScriptActors) StartJob(actor *ActorRecord, job ActorJob) uint16 {
	t.StopJob(actor)
	for index := range t.jobs {
		if t.jobs[index] == nil {
			t.jobs[index], actor.Job = actor, &job
			return 0
		}
	}
	return StatusNoJobSlot
}

func (t *ScriptActors) StopJob(actor *ActorRecord) {
	for index := range t.jobs {
		if t.jobs[index] == actor {
			t.jobs[index] = nil
		}
	}
	actor.Job = nil
}

func (t *ScriptActors) StopAllJobs() {
	for index, actor := range t.jobs {
		if actor != nil {
			t.jobs[index], actor.Job = nil, nil
		}
	}
}

// StepJobs runs one pass of the walk table, sending each endturn() and endwalk() at once.
func (h *GameHost) StepJobs(send func(actor, message string) (uint16, error)) (uint16, error) {
	for index := range h.Actors.jobs {
		actor := h.Actors.jobs[index]
		if actor == nil {
			continue
		}
		message := h.stepJob(actor)
		if message == "" {
			continue
		}
		status, err := send(actor.Name, message)
		if err != nil {
			return 0, err
		}
		if status != 0 {
			if h.Actors.jobs[index] != nil {
				h.Actors.StopJob(h.Actors.jobs[index])
			}
			return status, nil
		}
	}
	return 0, nil
}

func (h *GameHost) stepJob(actor *ActorRecord) string {
	job := actor.Job
	if job.Pause != 0 {
		return ""
	}
	actor.Placed = true
	if job.Heading >= 0 {
		if job.Near {
			actor.Position = job.Start
		}
		actor.Heading = NativeTurnStep(actor.Heading, job.Heading, actor.TurnRate)
		if actor.Heading != job.Heading {
			return ""
		}
		if job.TurnOnly {
			h.Actors.StopJob(actor)
		} else {
			job.Heading = -1
		}
		return "endturn()"
	}
	switch {
	case !job.Near:
		if !strings.EqualFold(actor.Set, h.currentSet()) {
			return ""
		}
		if !strings.EqualFold(job.Target, jobTargetCustom) {
			position, found := h.Env.ResolveStar(actor.Set, job.Target)
			if !found {
				return ""
			}
			actor.Position = position
		}
	case job.Path != nil:
		position, heading, walking := job.Path.Pass(h.Env.Heading)
		actor.Position, actor.Heading = position, heading
		if walking {
			return ""
		}
	default:
		job.Progress = min(job.Progress+int(actor.Speed), job.Distance)
		for axis := range job.Start {
			delta := int(job.Start[axis]) - int(job.End[axis])
			actor.Position[axis] = job.Start[axis] - int16(delta*job.Progress/job.Distance)
		}
		if job.Progress < job.Distance {
			return ""
		}
	}
	actor.Star = job.Target
	h.Actors.StopJob(actor)
	return "endwalk()"
}

func (h *GameHost) turnToDegree(actor *ActorRecord, heading int16) uint16 {
	return h.Actors.StartJob(actor, ActorJob{Heading: heading, TurnOnly: true, Near: h.actorInSet(actor), Start: actor.Position, Target: actor.Star})
}

func (h *GameHost) actorInSet(actor *ActorRecord) bool {
	set := h.currentSet()
	return set != "" && strings.EqualFold(actor.Set, set)
}

func (h *GameHost) walkToStar(actor *ActorRecord, star string) (uint16, error) {
	if h.Env.ResolveStar == nil || h.Env.Heading == nil {
		return 0, fmt.Errorf("walktostar has no star table or bearing function")
	}
	end, literal := parseCoordinateStar(star)
	if !h.actorInSet(actor) {
		actor.Star = "walknodata"
		if literal {
			star = jobTargetCustom
		}
		return h.Actors.StartJob(actor, ActorJob{Heading: actor.Heading, Target: star}), nil
	}
	if h.Env.ResolvePath != nil {
		if path, found := h.Env.ResolvePath(actor.Set, star, actor.Star, actor.Position); found && len(path.Points) >= 2 {
			actor.Star = "walkonpath"
			return h.Actors.StartJob(actor, ActorJob{Heading: h.Env.Heading(path.Points[0], path.Points[1]), Near: true, Start: actor.Position, Path: NewNativePathWalk(path, actor.Speed), Target: star}), nil
		}
	}
	if literal {
		star = jobTargetCustom
	} else {
		found := false
		if end, found = h.Env.ResolveStar(actor.Set, star); !found {
			return 0x0a, nil
		}
	}
	squares := uint64(0)
	for axis := range end {
		delta := int32(actor.Position[axis]) - int32(end[axis])
		squares += uint64(delta * delta)
	}
	distance := max(int(NativeIntegerSqrt(squares)&0xffff), 1)
	heading := h.Env.Heading(actor.Position, end)
	actor.Star = "walktostar"
	return h.Actors.StartJob(actor, ActorJob{Heading: heading, Near: true, Start: actor.Position, End: end, Distance: distance, Target: star}), nil
}

// ActorJobState is the saved form of an ActorJob with its table slot.
type ActorJobState struct {
	Slot     int                  `json:"slot"`
	Pause    int16                `json:"pause,omitempty"`
	Heading  int16                `json:"heading"`
	TurnOnly bool                 `json:"turnOnly,omitempty"`
	Near     bool                 `json:"near,omitempty"`
	Start    [3]int16             `json:"start"`
	End      [3]int16             `json:"end"`
	Distance int                  `json:"distance,omitempty"`
	Progress int                  `json:"progress,omitempty"`
	Path     *NativePathWalkState `json:"path,omitempty"`
	Target   string               `json:"target"`
}

func (t *ScriptActors) jobState(actor *ActorRecord) *ActorJobState {
	for slot, held := range t.jobs {
		if held != actor || actor.Job == nil {
			continue
		}
		job := actor.Job
		state := &ActorJobState{Slot: slot, Pause: job.Pause, Heading: job.Heading, TurnOnly: job.TurnOnly, Near: job.Near, Start: job.Start, End: job.End, Distance: job.Distance, Progress: job.Progress, Target: job.Target}
		if job.Path != nil {
			path := job.Path.Snapshot()
			state.Path = &path
		}
		return state
	}
	return nil
}

func (t *ScriptActors) restoreJob(actor *ActorRecord, state *ActorJobState) error {
	if state.Slot < 0 || state.Slot >= len(t.jobs) || t.jobs[state.Slot] != nil || state.Near && !state.TurnOnly && state.Path == nil && state.Distance < 1 {
		return fmt.Errorf("saved job of actor %q is invalid", actor.Name)
	}
	job := &ActorJob{Pause: state.Pause, Heading: state.Heading, TurnOnly: state.TurnOnly, Near: state.Near, Start: state.Start, End: state.End, Distance: state.Distance, Progress: state.Progress, Target: state.Target}
	if state.Path != nil {
		job.Path = RestoreNativePathWalk(*state.Path)
	}
	t.jobs[state.Slot], actor.Job = actor, job
	return nil
}
