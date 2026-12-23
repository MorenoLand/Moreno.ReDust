package game

import (
	"strconv"
	"strings"

	"redust/scripts"
)

type frames struct {
	chain []scripts.ScriptFrame
	err   error
	r     *Runtime
	file  string
}

// add appends a script to the chain; a target without a script still takes its place.
func (f *frames) add(label, me, target string, resource uint32) *frames {
	if f.err != nil {
		return f
	}
	program, err := f.r.program(f.file, resource)
	if err != nil {
		f.err = err
		return f
	}
	if program == nil {
		program = &scripts.Program{}
	}
	f.chain = append(f.chain, scripts.ScriptFrame{Program: program, Me: me, Target: target, Label: label})
	return f
}

func (f *frames) end() ([]scripts.ScriptFrame, uint16, error) {
	if f.err == nil {
		f.chain[len(f.chain)-1].Last = true
	}
	return f.chain, 0, f.err
}

func (r *Runtime) frames(file string) *frames { return &frames{r: r, file: file} }

// wireSends adds the sendto statements and their value forms.
func (r *Runtime) wireSends(h *host) {
	named := func(resolve func(name string) ([]scripts.ScriptFrame, uint16, error)) scripts.ChainResolver {
		return func(target scripts.ScriptValue) ([]scripts.ScriptFrame, uint16, error) {
			if target.Kind != kindText {
				return nil, scripts.ScriptStatusWrongType, nil
			}
			return resolve(target.Text)
		}
	}
	for name, resolve := range map[string]scripts.ChainResolver{
		"sendtoactor": named(r.actorChain), "sendtocast": named(r.castChain), "sendtoprop": named(r.propChain), "sendtoshop": named(r.shopChain),
		"sendtoflat": named(r.flatChain), "sendtoscene": named(r.sceneChain), "sendtopuppet": named(r.puppetChain), "sendtofloor": r.floorChain,
	} {
		h.commands[name] = func(call *scripts.ScriptCall) (int, uint16, error) { return call.Send(resolve, nil) }
		h.values[name+"fx"] = func(call *scripts.ScriptCall) (result scripts.Record, used int, status uint16, err error) {
			used, status, err = call.Send(resolve, &result)
			return result, used, status, err
		}
	}
	for name, resolve := range map[string]func() ([]scripts.ScriptFrame, uint16, error){"sendtostage": r.stageChain, "sendtoset": r.setChain, "sendtoboot": r.bootChain} {
		send := func(call *scripts.ScriptCall, result *scripts.Record) (int, uint16, error) {
			chain, status, err := resolve()
			if err != nil || status != 0 {
				return 0, status, err
			}
			return call.SendMessage(chain, result)
		}
		h.commands[name] = func(call *scripts.ScriptCall) (int, uint16, error) { return send(call, nil) }
		h.values[name+"fx"] = func(call *scripts.ScriptCall) (result scripts.Record, used int, status uint16, err error) {
			used, status, err = send(call, &result)
			return result, used, status, err
		}
	}
	button := func(call *scripts.ScriptCall, result *scripts.Record) (int, uint16, error) {
		return call.SendNested(named(r.flatChain), func(flat, target scripts.ScriptValue) ([]scripts.ScriptFrame, uint16, error) {
			if target.Kind != kindText {
				return nil, scripts.ScriptStatusWrongType, nil
			}
			return r.buttonChain(flat.Text, target.Text)
		}, result)
	}
	h.commands["sendtobutton"] = func(call *scripts.ScriptCall) (int, uint16, error) { return button(call, nil) }
	h.values["sendtobuttonfx"] = func(call *scripts.ScriptCall) (result scripts.Record, used int, status uint16, err error) {
		used, status, err = button(call, &result)
		return result, used, status, err
	}
}

func (r *Runtime) bootChain() ([]scripts.ScriptFrame, uint16, error) {
	return r.frames(bootFile).add("Boot Script: ", "System", "System", 1).end()
}

func (r *Runtime) actorChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	actor, status := r.actors.Lookup(name)
	if status != 0 {
		return nil, status, nil
	}
	source := r.actorSources[actor]
	return r.frames(source.cast.Name).add("Actor Script: ", actor.Name, actor.Name, source.record.Program).add("Cast Script: ", source.cast.ScriptName, actor.Name, source.cast.ScriptResource).end()
}

func (r *Runtime) castChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	cast, index := r.castNamed(name)
	if index < 0 {
		return nil, scripts.StatusNameNotFound, nil
	}
	return r.frames(cast.Name).add("Cast Script: ", cast.ScriptName, cast.ScriptName, cast.ScriptResource).end()
}

func (r *Runtime) propChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	source, found := r.propSources[strings.ToLower(name)]
	shop, index := r.shopNamed(source.shop)
	if !found || index < 0 {
		return nil, scripts.StatusNameNotFound, nil
	}
	prop, _ := r.props.Lookup(name)
	return r.frames(shop.file).add("Prop Script: ", prop.Name, prop.Name, source.definition.ScriptResource).add("Shop Script: ", shop.name, prop.Name, shop.script).end()
}

func (r *Runtime) shopChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	shop, index := r.shopNamed(name)
	if index < 0 {
		return nil, scripts.StatusNameNotFound, nil
	}
	return r.frames(shop.file).add("Shop Script: ", shop.name, shop.name, shop.script).end()
}

func (r *Runtime) stageChain() ([]scripts.ScriptFrame, uint16, error) {
	if r.stage == nil {
		return nil, scripts.StatusNoActiveStage, nil
	}
	return r.frames(r.stage.Path).add("Stage Script: ", r.stageName(), r.stageName(), r.stage.HeaderValue).end()
}

func (r *Runtime) flatChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	if r.stage == nil {
		return nil, scripts.StatusNoActiveStage, nil
	}
	index, found := r.flatIndex(name)
	if !found {
		return nil, scripts.StatusNameNotFound, nil
	}
	flat := r.flatName(index)
	return r.frames(r.stage.Path).add("Flat Script: ", flat, flat, r.stage.Scenes[index].Fields[0]).add("Stage Script: ", r.stageName(), flat, r.stage.HeaderValue).end()
}

func (r *Runtime) buttonChain(flat, name string) ([]scripts.ScriptFrame, uint16, error) {
	index, _ := r.flatIndex(flat)
	buttons, err := r.buttons(index)
	if err != nil {
		return nil, 0, err
	}
	for _, button := range buttons {
		if target := pascal(button.Name); strings.EqualFold(target, name) {
			return r.frames(r.stage.Path).add("Button Script: ", target, target, button.ScriptResource).add("Flat Script: ", r.flatName(index), target, r.stage.Scenes[index].Fields[0]).add("Stage Script: ", r.stageName(), target, r.stage.HeaderValue).end()
		}
	}
	return nil, scripts.StatusNameNotFound, nil
}

func (r *Runtime) setChain() ([]scripts.ScriptFrame, uint16, error) {
	if r.set == nil {
		return nil, statusNoSet, nil
	}
	return r.frames(r.set.File()).add("Set Script: ", r.set.Name(), r.set.Name(), r.set.ScriptResource()).end()
}

func (r *Runtime) sceneChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	if r.set == nil {
		return nil, statusNoSet, nil
	}
	view, found := r.sceneView(name)
	if !found {
		return nil, scripts.StatusNameNotFound, nil
	}
	scene, chain := pascal(view.Name), r.frames(r.set.File())
	if view.Scripted != 0 {
		chain.add("Scene Script: ", scene, scene, view.Resource)
	}
	floor, _ := r.set.SceneScriptResource(view.ReferenceIndex)
	return chain.add("Floor Script: ", strconv.Itoa(int(int16(view.ReferenceIndex))), scene, floor).add("Set Script: ", r.set.Name(), scene, r.set.ScriptResource()).end()
}

func (r *Runtime) floorChain(target scripts.ScriptValue) ([]scripts.ScriptFrame, uint16, error) {
	if r.set == nil {
		return nil, statusNoSet, nil
	}
	if target.Kind != kindNumber {
		return nil, scripts.ScriptStatusWrongType, nil
	}
	if target.Int < 0 || target.Int > 31 {
		return nil, scripts.StatusNameNotFound, nil
	}
	name := strconv.Itoa(int(target.Int) + 1)
	resource, _ := r.set.SceneScriptResource(uint16(target.Int))
	return r.frames(r.set.File()).add("Floor Script: ", name, name, resource).end()
}

func (r *Runtime) puppetChain(name string) ([]scripts.ScriptFrame, uint16, error) {
	if r.puppet == nil {
		return nil, statusNoPuppet, nil
	}
	for _, script := range r.puppet.file.Scripts {
		if strings.EqualFold(script.Name, name) {
			return r.frames(r.puppet.name).add("Puppet Script: ", script.Name, script.Name, script.Resource).end()
		}
	}
	return nil, scripts.StatusNameNotFound, nil
}
