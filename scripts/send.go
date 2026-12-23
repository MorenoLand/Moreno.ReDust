package scripts

// ChainResolver returns the frames a sendto message is searched in for one target.
type ChainResolver func(target ScriptValue) (chain []ScriptFrame, status uint16, err error)

// Send runs `op(target, message(args))`, storing the message's return value when result is set.
func (c *ScriptCall) Send(resolve ChainResolver, result *Record) (int, uint16, error) {
	if c.Kind(c.Start+1) != opOpen {
		return 0, ScriptStatusMalformed, nil
	}
	record, used, status, err := c.Eval(c.Start + 2)
	if err != nil || status != 0 {
		return 0, status, err
	}
	target, status, err := c.Interpreter.Value(record)
	if err != nil || status != 0 {
		return 0, status, err
	}
	at := c.Start + 2 + used
	if c.Kind(at) != opComma {
		return 0, ScriptStatusMissingComma, nil
	}
	chain, status, err := resolve(target)
	if err != nil || status != 0 {
		return 0, status, err
	}
	return c.sendMessage(chain, at+1, result)
}

// SendMessage runs `op(message(args))` against a fixed chain.
func (c *ScriptCall) SendMessage(chain []ScriptFrame, result *Record) (int, uint16, error) {
	if c.Kind(c.Start+1) != opOpen {
		return 0, ScriptStatusMalformed, nil
	}
	return c.sendMessage(chain, c.Start+2, result)
}

func (c *ScriptCall) sendMessage(chain []ScriptFrame, message int, result *Record) (int, uint16, error) {
	used, status, err := c.Interpreter.callCode(chain, 0, c.Chain, c.FrameIndex, c.Locals, c.Program, message, result)
	if err != nil || status != 0 {
		return 0, status, err
	}
	if c.Kind(message+used) != opClose {
		return 0, ScriptStatusMalformed, nil
	}
	return message + used + 1 - c.Start, 0, nil
}

// SendNested runs `op(outer, target, message(args))`; resolve sees both names once each was found.
func (c *ScriptCall) SendNested(outer ChainResolver, resolve func(outer, target ScriptValue) ([]ScriptFrame, uint16, error), result *Record) (int, uint16, error) {
	if c.Kind(c.Start+1) != opOpen {
		return 0, ScriptStatusMalformed, nil
	}
	var names [2]ScriptValue
	at := c.Start + 2
	for index := range names {
		record, used, status, err := c.Eval(at)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if names[index], status, err = c.Interpreter.Value(record); err != nil || status != 0 {
			return 0, status, err
		}
		if at += used; c.Kind(at) != opComma {
			return 0, ScriptStatusMissingComma, nil
		}
		at++
	}
	if _, status, err := outer(names[0]); err != nil || status != 0 {
		return 0, status, err
	}
	chain, status, err := resolve(names[0], names[1])
	if err != nil || status != 0 {
		return 0, status, err
	}
	return c.sendMessage(chain, at, result)
}

// EffectArguments reads `visualeffect(keyword, ticks)`; the keyword is a record of its own kind.
func (c *ScriptCall) EffectArguments() (ticks int32, effect uint16, used int, status uint16, err error) {
	if c.Kind(c.Start+1) != opOpen {
		return 0, 0, 0, ScriptStatusMalformed, nil
	}
	if effect = c.Kind(c.Start + 2); !ScreenEffectKeyword(effect) {
		return 0, 0, 0, ScriptStatusWrongType, nil
	}
	if c.Kind(c.Start+3) != opComma {
		return 0, 0, 0, ScriptStatusMissingComma, nil
	}
	value, count, status, err := c.Eval(c.Start + 4)
	if err != nil || status != 0 {
		return 0, 0, 0, status, err
	}
	if value.Kind != 4 {
		return 0, 0, 0, ScriptStatusWrongType, nil
	}
	if c.Kind(c.Start+4+count) != opClose {
		return 0, 0, 0, ScriptStatusMalformed, nil
	}
	return int32(value.Data), effect, 4 + count + 1, 0, nil
}
