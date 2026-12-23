package scripts

import (
	"strings"
)

type ActorIdleStep struct {
	Pose           string
	Callback       string
	Remaining      int32
	TurnToCamera   bool
	TurnBy         int16
	Attention      int32
	ClearAttention bool
}

func CastActorMouseDownScene(actorName string, day, distance, hotDistance int) (string, bool) {
	if strings.EqualFold(actorName, "dog") && day != 5 && distance < hotDistance {
		return "Scene G12", true
	}
	return "", false
}

func DogIdleStep(callback string, random *NativeRandom) (ActorIdleStep, bool) {
	if random == nil {
		return ActorIdleStep{}, false
	}
	switch strings.ToLower(callback) {
	case "doright":
		return ActorIdleStep{Pose: "stand", Callback: "lookright", Remaining: int32(random.Inclusive(40) + 10)}, true
	case "lookright":
		return ActorIdleStep{Pose: "alt", Callback: "doleft", Remaining: int32(random.Inclusive(5))}, true
	case "doleft":
		return ActorIdleStep{Pose: "left", Callback: "lookleft", Remaining: int32(random.Inclusive(40) + 10)}, true
	case "lookleft":
		return ActorIdleStep{Pose: "alt", Callback: "doright", Remaining: int32(random.Inclusive(5))}, true
	default:
		return ActorIdleStep{}, false
	}
}

func HelpIdleStep(callback string, near, dogVisible bool, day int, phase int16) (ActorIdleStep, bool) {
	if !strings.EqualFold(callback, "helpidle") {
		return ActorIdleStep{}, false
	}
	step := ActorIdleStep{Pose: "stand", Callback: "helpidle", Remaining: 19}
	if near {
		step.TurnToCamera = true
		if day == 1 && !dogVisible && phase < 3 {
			step.Attention = 5
		}
	} else {
		step.ClearAttention = true
	}
	return step, true
}

func LeroyIdleStep(callback string, near, starred bool, phase int16, random *NativeRandom) (ActorIdleStep, bool) {
	switch strings.ToLower(callback) {
	case "toidle":
		return ActorIdleStep{Pose: "stand", Callback: "leroyidle", Remaining: 20}, true
	case "leroyidle":
		if random == nil {
			return ActorIdleStep{}, false
		}
		if random.Inclusive(100) < 8 {
			return ActorIdleStep{Pose: "drink", Callback: "toidle", Remaining: 25}, true
		}
		step := ActorIdleStep{Pose: "stand", Callback: "leroyidle", Remaining: 20}
		if near {
			step.TurnToCamera = true
			if starred && phase == 0 {
				step.Attention = 10
			}
		} else {
			step.ClearAttention = true
		}
		return step, true
	default:
		return ActorIdleStep{}, false
	}
}

func NativeTurnStep(current, target, speed int16) int16 {
	const maximum = 255
	position, destination, rate := int(current), int(target), int(speed)
	if position < destination {
		if destination-position < maximum-destination+position {
			position += rate
			if destination < position {
				return target
			}
			return int16(position)
		}
		position -= rate
		if position < 0 {
			position += maximum
			if position < destination {
				return target
			}
		}
		return int16(position)
	}
	if position-destination < maximum-position+destination {
		position -= rate
		if position < destination {
			return target
		}
		return int16(position)
	}
	position += rate
	if maximum <= position {
		position -= maximum
		if destination < position {
			return target
		}
	}
	return int16(position)
}

func LeroyMouseDownAction(day, distance, hotDistance int) bool {
	return day != 5 && distance < hotDistance
}

func NativeWalktopuppetAxisAligned(actor, player [3]int16) bool {
	return int(player[0])/256-int(actor[0])/256 == 0 || int(player[1])/256-int(actor[1])/256 == 0
}

func NativeIntegerSqrt(value uint64) uint64 {
	result, bit := uint64(0), uint64(1)<<62
	for bit > value {
		bit >>= 2
	}
	for bit != 0 {
		if value >= result+bit {
			value -= result + bit
			result = (result >> 1) + bit
		} else {
			result >>= 1
		}
		bit >>= 2
	}
	return result
}

type TownCastIdleResult struct {
	Star      string
	Remaining int32
}

func TownCastIdleStep(callback, star string, random *NativeRandom) (TownCastIdleResult, bool) {
	if random == nil {
		return TownCastIdleResult{}, false
	}
	step := TownCastIdleResult{Star: star, Remaining: 17}
	switch strings.ToLower(callback) {
	case "buickidle":
		step.Remaining = 21
		if random.Inclusive(100) < 6 {
			switch strings.ToLower(star) {
			case "town.blood1":
				step.Star = "town.blood2"
			case "town.blood2":
				step.Star = "town.blood1"
			}
		}
	case "marieidle":
		if random.Inclusive(100) < 6 {
			if random.Inclusive(2) == 1 {
				switch strings.ToLower(star) {
				case "town.jones1":
					step.Star = "town.jones2"
				case "town.jones2":
					step.Star = "town.marie1"
				case "town.marie1":
					step.Star = "town.jones1"
				}
			} else {
				switch strings.ToLower(star) {
				case "town.jones1":
					step.Star = "town.marie1"
				case "town.jones2":
					step.Star = "town.jones1"
				case "town.marie1":
					step.Star = "town.jones2"
				}
			}
		}
	default:
		return TownCastIdleResult{}, false
	}
	return step, true
}
