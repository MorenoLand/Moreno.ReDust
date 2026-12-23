package audio

import (
	"maps"
	"slices"
	"strings"

	ebitenaudio "github.com/hajimehoshi/ebiten/v2/audio"

	"redust/assets"
)

// OpenTrack is one entry of the engine's open track file array
// (DAT_004599F8, 0x26 bytes each, FUN_0040E250): the file's sound bank and the
// internal name closetrackfile and playtheme match.
type OpenTrack struct {
	File string
	Name string
	Bank *SoundBank
}

// defaultPan is the pan word a freshly built sound record holds (FUN_00434A10
// writes 0x80 at record +0x31), so a sound that soundpan never set reads 128.
const defaultPan = 128

// NoSound is what currentsound and currentvoice answer when nothing plays.
const NoSound = "None"

// soundChannel is one of the two sound channels, native channels 1 and 2 (the
// record copies at DAT_004465A0 and DAT_00446608). A channel keeps the resource
// index of the sound it was given (record +0x39), which FUN_00434B80 clears
// once the device reports the channel done, and the sound's spelling (record
// +0x45) and bank, which closetrackfile uses to stop the channel.
type soundChannel struct {
	resource uint32
	name     string
	bank     *SoundBank
	player   *Player
}

// Tracks is the open track file list with the sound channels scripts drive:
// sounds, per-sound loop flags, volumes and pans, and the voice channel.
type Tracks struct {
	workspace assets.Workspace
	// Resolve maps a track name to its asset path through the stage-file search
	// (FUN_004178C0), which opentrackfile runs. Nil, or a name it does not resolve, uses DATA/.
	Resolve   func(name string) (path string, ok bool)
	context   *ebitenaudio.Context
	open      []*OpenTrack
	loops     map[string]bool
	volumes   map[string]uint8
	pans      map[string]uint8
	voice     *Player
	voiceName string
	voiceBank *SoundBank
	// channels are the two sound channels bothsound plays on (native 1 and 2).
	channels [2]soundChannel
	// OnClose is told when a track is released, so a theme playing from it
	// can be stopped.
	OnClose func(track *OpenTrack)
}

// NewTracks returns an empty list. The context may be nil, in which case
// the files are tracked but nothing sounds.
func NewTracks(workspace assets.Workspace, context *ebitenaudio.Context) *Tracks {
	return &Tracks{workspace: workspace, context: context, loops: map[string]bool{}, volumes: map[string]uint8{}, pans: map[string]uint8{}}
}

// Open returns the open tracks in the order they were opened.
func (t *Tracks) Open() []*OpenTrack { return t.open }

// Find is FUN_0040F2F0: the open track whose internal name matches.
func (t *Tracks) Find(name string) *OpenTrack {
	for _, track := range t.open {
		if strings.EqualFold(track.Name, name) {
			return track
		}
	}
	return nil
}

// TrackCount is counttracks (FUN_0040F010): the number of open track files,
// DAT_004599FC.
func (t *Tracks) TrackCount() int { return len(t.open) }

// TrackName is the lookup behind indextotrack (FUN_0040F040): the internal name
// at +0x16 of the 1-based open track. found is false outside 1..count, which
// is status 0x0A.
func (t *Tracks) TrackName(index int) (name string, found bool) {
	if index < 1 || index > len(t.open) {
		return "", false
	}
	return t.open[index-1].Name, true
}

// OpenTrack is opentrackfile.
func (t *Tracks) OpenTrack(file string) error {
	path := strings.ToUpper(strings.ReplaceAll(file, `\`, "/"))
	if !strings.Contains(path, "/") {
		path = "DATA/" + path
	}
	if t.Resolve != nil {
		if resolved, ok := t.Resolve(file); ok {
			path = resolved
		}
	}
	bank, err := OpenSoundBank(t.workspace, path)
	if err != nil {
		return err
	}
	t.open = append(t.open, &OpenTrack{File: path, Name: bank.ThemeName(), Bank: bank})
	return nil
}

// CloseTrack is closetrackfile (FUN_0040E540): the first entry whose name
// matches is freed together with its sounds (FUN_0040E650 -> FUN_00434C40).
func (t *Tracks) CloseTrack(name string) bool {
	for index, track := range t.open {
		if !strings.EqualFold(track.Name, name) {
			continue
		}
		if t.OnClose != nil {
			t.OnClose(track)
		}
		// FUN_00434C40 halts the channels whose sound came from the track.
		if t.voiceBank == track.Bank {
			t.HaltVoice()
		}
		for channel := range t.channels {
			if t.channels[channel].bank == track.Bank {
				t.stopChannel(channel)
			}
		}
		_ = track.Bank.Close()
		t.open = append(t.open[:index], t.open[index+1:]...)
		// FUN_0040E650 frees the closed track's sound records, and a reopened
		// sound is rebuilt with its defaults (FUN_00434A10): unlooped, full level, centred.
		closed := func(sound string) bool { return t.lookup(sound) == nil }
		maps.DeleteFunc(t.pans, func(sound string, _ uint8) bool { return closed(sound) })
		maps.DeleteFunc(t.volumes, func(sound string, _ uint8) bool { return closed(sound) })
		maps.DeleteFunc(t.loops, func(sound string, _ bool) bool { return closed(sound) })
		return true
	}
	return false
}

// lookup is FUN_0040F210: the first open track whose first sound table holds the sound. The
// voice table is not searched.
func (t *Tracks) lookup(name string) *OpenTrack {
	for _, track := range t.open {
		if track.Bank.HasFirstTable(name) {
			return track
		}
	}
	return nil
}

// Has reports whether an open track holds the sound.
func (t *Tracks) Has(name string) bool { return t.lookup(name) != nil }

// Volume is the level soundvol set for the sound, 255 by default.
func (t *Tracks) Volume(name string) uint8 {
	if level, ok := t.volumes[strings.ToLower(name)]; ok {
		return level
	}
	return 255
}

// SetVolume is soundvol (FUN_0040E910); a playing loop follows it.
func (t *Tracks) SetVolume(name string, level int) {
	if level < 0 {
		level = 0
	} else if level > 255 {
		level = 255
	}
	key := strings.ToLower(name)
	t.volumes[key] = uint8(level)
	t.eachPlaying(key, func(player *Player) { player.SetVolume(float64(level) / 255) })
}

// Volumes copies the levels scripts have set.
func (t *Tracks) Volumes() map[string]uint8 { return maps.Clone(t.volumes) }

// Pan is soundpan's value (FUN_0040EDC0 -> FUN_004354C0): the sound's pan word,
// defaultPan until soundpan sets it. found is false when no open track holds
// the sound.
func (t *Tracks) Pan(name string) (int, bool) {
	if t.lookup(name) == nil {
		return 0, false
	}
	if stored, ok := t.pans[strings.ToLower(name)]; ok {
		return int(stored), true
	}
	return defaultPan, true
}

// SetPan is soundpan (FUN_0040EAF0 -> FUN_004354D0): the level is clamped to
// 0..255 and stored on the sound. FUN_004354D0 has no audio gate, so the pan is
// kept whether or not the audio system is up. The port has no pan control in
// its playback (ebitengine players are not panned), and no cached native reader
// of the pan word was found, so the value is stored only.
func (t *Tracks) SetPan(name string, level int) bool {
	if t.lookup(name) == nil {
		return false
	}
	if level < 0 {
		level = 0
	} else if level > 255 {
		level = 255
	}
	t.pans[strings.ToLower(name)] = uint8(level)
	return true
}

// SampleRate is soundrate (FUN_0040EC70): the sound's sample rate from its
// resource header (11025, 22050 or 44100). It is read-only: the native command
// dispatcher has no soundrate statement, so nothing here sets it.
func (t *Tracks) SampleRate(name string) (int, bool, error) {
	track := t.lookup(name)
	if track == nil {
		return 0, false, nil
	}
	rate, err := track.Bank.SampleRate(strings.ToLower(name))
	return rate, true, err
}

// WaveVolume is the wavevolume getter (FUN_00434970): the application level
// 0..9, or 0 while the audio system is down (DAT_0045E068 clear). The port
// stands a nil audio context for that flag; the mapping is inferred, since the
// init path that sets DAT_0045E068 is not traced here.
func (t *Tracks) WaveVolume() int {
	if t.context == nil {
		return 0
	}
	return WaveVolume()
}

// SetWaveVolume is the wavevolume setter (FUN_004349A0): ignored while the
// audio system is down. The statement checks 0..9 before this is reached.
func (t *Tracks) SetWaveVolume(level int) error {
	if t.context == nil {
		return nil
	}
	return SetWaveVolume(level)
}

// eachPlaying visits every channel, voice included, that plays the named sound.
func (t *Tracks) eachPlaying(key string, visit func(player *Player)) {
	for index := range t.channels {
		if strings.EqualFold(t.channels[index].name, key) && t.channels[index].busy() {
			visit(t.channels[index].player)
		}
	}
	if strings.EqualFold(t.voiceName, key) && t.voice.IsPlaying() {
		visit(t.voice)
	}
}

// playVoice is voicesound (FUN_0040E870 -> FUN_00435300): it always takes the voice channel.
func (t *Tracks) playVoice(name string) (found bool, err error) {
	track := t.lookup(name)
	if track == nil || t.context == nil {
		return track != nil, nil
	}
	t.HaltVoice()
	key := strings.ToLower(name)
	player, err := track.Bank.Start(t.context, key, t.Volume(name), t.loops[key])
	if err != nil {
		return true, err
	}
	t.voice, t.voiceName, t.voiceBank = player, track.Bank.Spelling(key), track.Bank
	return true, nil
}

// channelFor gives the channel a sound goes to, and whether it plays at all. bothsound
// (FUN_00435240) always takes the channel with the lower resource; singlesound and dualsound
// (FUN_00435050) only with a higher one that the other channel does not hold; multiplesound
// (FUN_00435140) also with an equal one, and it restarts a sound on the channel that holds it.
func (t *Tracks) channelFor(statement string, resource uint32) (int, bool) {
	low, high := 1, 0
	if t.channels[0].resource < t.channels[1].resource {
		low, high = 0, 1
	}
	switch statement {
	case "singlesound", "dualsound":
		return low, resource > t.channels[low].resource && resource != t.channels[high].resource
	case "multiplesound":
		if resource == t.channels[high].resource {
			return high, true
		}
		return low, resource >= t.channels[low].resource
	}
	return low, true
}

// StartSound runs a sound statement: the first sound table of each open track is searched
// (FUN_0040F210), and the sound starts on the statement's channel. With the audio system down
// (DAT_0045E068 clear) the search still runs and nothing is queued.
func (t *Tracks) StartSound(statement, name string) (found bool, err error) {
	if statement == "voicesound" {
		return t.playVoice(name)
	}
	track := t.lookup(name)
	if track == nil {
		return false, nil
	}
	if t.context == nil {
		return true, nil
	}
	t.pollChannels()
	key := strings.ToLower(name)
	index, plays := t.channelFor(statement, track.Bank.Resource(key))
	if !plays {
		return true, nil
	}
	// FUN_00433F00 stops what the channel was playing (FUN_00433B50) first.
	t.stopChannel(index)
	t.channels[index] = soundChannel{resource: track.Bank.Resource(key), name: track.Bank.Spelling(key), bank: track.Bank}
	player, err := track.Bank.Start(t.context, key, t.Volume(name), t.loops[key])
	if err != nil {
		return true, err
	}
	t.channels[index].player = player
	return true, nil
}

// pollChannels is the clean-up FUN_00434B80 runs before the channels are read:
// a channel whose device has finished loses its resource index, and the
// finished player is released.
func (t *Tracks) pollChannels() {
	for index := range t.channels {
		if t.channels[index].busy() {
			continue
		}
		t.stopChannel(index)
		t.channels[index] = soundChannel{}
	}
}

// stopChannel halts a sound channel's player. The channel keeps its resource
// index until the next poll, as the native record does.
func (t *Tracks) stopChannel(index int) {
	if player := t.channels[index].player; player != nil {
		_ = player.Close()
	}
	t.channels[index].player = nil
}

// busy is the port's stand-in for the device's channel-busy predicate
// (FUN_00433300): the channel's player is still playing.
func (c *soundChannel) busy() bool { return c.player.IsPlaying() }

// VoiceDone is voicedone (FUN_0040EEB0 -> FUN_00434C10): true when the voice
// channel (native channel 0) holds no sound after the poll. The poll is the one
// CurrentVoice runs. It is true while the audio system is down.
func (t *Tracks) VoiceDone() bool {
	if t.context == nil {
		return true
	}
	return !t.voice.IsPlaying()
}

// SoundDone is sounddone (FUN_0040EE80 -> FUN_00434BE0): true when neither sound
// channel holds a sound after the poll. It is true while the audio system is
// down, as the native gate returns before it reads the channels.
func (t *Tracks) SoundDone() bool {
	if t.context == nil {
		return true
	}
	t.pollChannels()
	return t.channels[0].resource == 0 && t.channels[1].resource == 0
}

// CurrentSound is currentsound (FUN_0040F0F0 -> FUN_00434EF0): the name of the
// sound the sound channels report. A busy channel is reported alone. When both
// are busy, channel 1 is reported if channel 2's resource index is below
// channel 1's, and channel 2 otherwise. It returns NoSound when neither channel
// is busy, and when the audio system is down. FUN_00434EF0 does not poll, so the
// indices are read as they stand.
func (t *Tracks) CurrentSound() string {
	if t.context == nil {
		return NoSound
	}
	busy1, busy2 := t.channels[0].busy(), t.channels[1].busy()
	switch {
	case busy1 && busy2:
		if t.channels[1].resource < t.channels[0].resource {
			return t.channels[0].name
		}
		return t.channels[1].name
	case busy2:
		return t.channels[1].name
	case busy1:
		return t.channels[0].name
	}
	return NoSound
}

// SoundLoop is the soundloop statement (FUN_004354F0). It only sets the sound's loop word, for the
// next time it starts and for the channels playing it now; a cleared loop ends after its pass.
func (t *Tracks) SoundLoop(name string, on bool) bool {
	if t.lookup(name) == nil {
		return false
	}
	key := strings.ToLower(name)
	if on {
		t.loops[key] = true
	} else {
		delete(t.loops, key)
	}
	t.eachPlaying(key, func(player *Player) { player.SetLoop(on) })
	return true
}

// Loops copies the names of the sounds whose loop word is set.
func (t *Tracks) Loops() []string { return slices.Sorted(maps.Keys(t.loops)) }

// Looping is the soundloop value: found is false when no open track holds
// the sound.
func (t *Tracks) Looping(name string) (looping, found bool) {
	if t.lookup(name) == nil {
		return false, false
	}
	return t.loops[strings.ToLower(name)], true
}

// HaltSound stops the two sound channels (FUN_0040E8D0).
func (t *Tracks) HaltSound() {
	// FUN_00434C90 with (1,1,0,0) halts the two sound channels.
	for index := range t.channels {
		t.stopChannel(index)
	}
}

// HaltVoice stops the voice channel (FUN_0040E8F0).
func (t *Tracks) HaltVoice() {
	if t.voice != nil {
		_ = t.voice.Close()
	}
	t.voice, t.voiceName, t.voiceBank = nil, "", nil
}

// CurrentVoice is currentvoice (FUN_00434D70): the sound on the voice channel while it plays, else NoSound.
func (t *Tracks) CurrentVoice() string {
	if !t.voice.IsPlaying() {
		return NoSound
	}
	return t.voiceName
}

// SoundCount is countsounds (FUN_0040EEE0): the count of the first row array of
// the open track whose internal name matches (record +4, the header word at
// 0x18). found is false when no open track has the name (status 0x0A).
func (t *Tracks) SoundCount(name string) (count int, found bool, err error) {
	track := t.Find(name)
	if track == nil {
		return 0, false, nil
	}
	count, _, err = track.Bank.soundRows()
	return count, true, err
}

// SoundName is the lookup behind indextosound (FUN_0040EF60): the Pascal name
// in row index (1-based) of the matching track's first row array, which
// FUN_00434A10 copies to the row's +0x45 field. The caller checks 1..count
// first; found is false only when the row is outside the array.
func (t *Tracks) SoundName(name string, index int) (sound string, found bool, err error) {
	track := t.Find(name)
	if track == nil {
		return "", false, nil
	}
	_, names, err := track.Bank.soundRows()
	if err != nil {
		return "", false, err
	}
	if index < 1 || index > len(names) {
		return "", false, nil
	}
	return names[index-1], true, nil
}

// Close stops every sound and releases every open track.
func (t *Tracks) Close() {
	t.HaltSound()
	t.HaltVoice()
	for len(t.open) > 0 {
		t.CloseTrack(t.open[0].Name)
	}
}
