package scripts

import (
	"fmt"
	"strings"
)

// The result slot DAT_00459720 is read by one native, the result value, and
// written by several. Verified from the cached exports:
//
//	FUN_004153E0  hittest 20070 (value)    writes a label, then returns a name
//	FUN_00425CD0  result 16010 (statement) copies a string register into the slot
//	FUN_00415C20  result 16010 (value)     *status = 0; returns a copy of the slot
//	FUN_00418930  script-entry clear       copies the zero-length string
//	FUN_0040D090  indextoactor 20013       writes the owning cast's name
//	FUN_00421210  indextoprop 20032        writes the owning shop's name
//
// The port writes the slot from hittest, the result statement, indextoactor and
// indextoprop. ClearResultBuffer (scriptentry.go) is the script-entry clear, which
// no runtime path calls yet.
//
// The slot holds a Pascal string: a length byte then the text. FUN_0042E6C0
// copies the length byte and that many bytes, and FUN_00421F60 stores the copy
// in a string register. A zero value of ScriptContextState is an empty slot.

// Labels hittest writes into the slot. Each is the Pascal string at the address
// named in the comment; the text sits one byte past the address Ghidra names,
// as FUN_00427FC0 reads them (scripts/stringpool.go holds the same addresses).
const (
	// HitLabelActor is DAT_0045D0EC, text at 0x0045D0ED.
	HitLabelActor = "actor"
	// HitLabelProp is DAT_0045D440, text at 0x0045D441.
	HitLabelProp = "prop"
	// HitLabelScene is DAT_0045D438, text at 0x0045D439.
	HitLabelScene = "scene"
	// HitLabelFlat is DAT_0045D430, text at 0x0045D431.
	HitLabelFlat = "flat"
	// HitLabelButton is DAT_0045D4E4, text at 0x0045D4E5.
	HitLabelButton = "button"
	// HitLabelNone is DAT_0045D368, text at 0x0045D369.
	HitLabelNone = "none"
)

// SetResult writes the text result() answers.
func (h *GameHost) SetResult(text string) { h.setResultText(text) }

// setResultText writes a name into the result slot as a Pascal string, the form
// FUN_0042E6C0 copies: the length byte, then the text.
func (h *GameHost) setResultText(name string) {
	h.context.ResultBuffer = PascalFromCString(name)
}

// actorCastResult is the slot write of FUN_0040D090 on its success path. FUN_0040D940
// finds the cast record whose dword 0 equals the actor's dword +2 (FUN_0040C1F0 stores
// *param_1 there, which castwarm matches against the cast record's dword 0), and the
// cast's Pascal name at record +0x0C is copied into the slot. The port finds the cast by its native name, ActorRecord.Cast, in the
// cast table. A miss is status 0x0A with the slot untouched.
func (h *GameHost) actorCastResult(actor *ActorRecord) uint16 {
	for index := 0; index < h.Env.CastCount(); index++ {
		if name, ok := h.Env.CastName(index); ok && strings.EqualFold(name, actor.Cast) {
			h.setResultText(name)
			return 0
		}
	}
	return 0x0a
}

// propShopResult is the slot write of FUN_00421210 on its success path. FUN_004215F0
// finds the shop record whose dword 0 equals the prop's dword +2, the owner shop handle
// FUN_00420370 writes, and the shop's Pascal name at record +0x0C is copied into the
// slot. The port takes the owner from its prop hook, the same owner the sendtoprop chain
// resolves, and matches it against the open shops. A miss is status 0x0A with the slot
// untouched.
func (h *GameHost) propShopResult(prop string) uint16 {
	shop := h.Env.PropShop(prop)
	for _, open := range h.Shops {
		if strings.EqualFold(open, shop) {
			h.setResultText(open)
			return 0
		}
	}
	return 0x0a
}

// resultValue is FUN_00415C20, result 16010 as a value: *status = 0 and a copy of
// the slot. Any argument makes the dispatcher's ')' check fail with status 2, so
// the handler's own result is only returned for the empty call.
func (h *GameHost) resultValue(call *ScriptCall) (Record, int, uint16, error) {
	args, consumed, status, err := call.Args()
	if err != nil || status != 0 {
		return Record{}, 0, status, err
	}
	if len(args) > 0 {
		return Record{}, 0, ScriptStatusMalformed, nil
	}
	record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: PascalTextOf(h.context.ResultBuffer)})
	if err != nil || status != 0 {
		return Record{}, 0, status, err
	}
	return record, consumed, 0, nil
}

// resultStatement is FUN_00425CD0, result 16010 as a statement. The expression's
// status passes through. A string is copied into the slot (FUN_00421FC0); any
// other type is 0x0E with the slot untouched. FUN_00421FC0 also frees the string
// register it read; that release is the expression evaluator's job here and is
// not separately traced.
func (h *GameHost) resultStatement(call *ScriptCall) (int, uint16, error) {
	args, consumed, status, err := call.Args()
	if err != nil || status != 0 {
		return 0, status, err
	}
	if len(args) == 0 {
		return 0, 0, fmt.Errorf("%w: result with no argument (FUN_004220A0 on an empty expression is not traced)", ErrHostOpcodeUnimplemented)
	}
	if args[0].Kind != 3 {
		return 0, ScriptStatusWrongType, nil
	}
	if len(args[0].Text) > PascalMaxLength {
		return 0, 0, fmt.Errorf("%w: result of %d bytes is longer than the 255-byte Pascal slot (FUN_0042E6C0 overflow not traced)", ErrHostOpcodeUnimplemented, len(args[0].Text))
	}
	h.context.ResultBuffer = append([]byte{byte(len(args[0].Text))}, args[0].Text...)
	if len(args) > 1 {
		return 0, ScriptStatusMalformed, nil
	}
	return consumed, 0, nil
}
