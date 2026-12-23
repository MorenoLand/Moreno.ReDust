//go:build js && wasm

package save

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall/js"
)

const storagePrefix = "redust/"

func storage() js.Value { return js.Global().Get("localStorage") }

func storageKey(path string) string { return storagePrefix + strings.ToLower(filepath.Base(path)) }

// List names the saved games the browser keeps for this page.
func List(string) (names []string) {
	for index := range storage().Get("length").Int() {
		if name, found := strings.CutPrefix(storage().Call("key", index).String(), storagePrefix); found {
			names = append(names, strings.TrimSuffix(name, "."+NativeFileTypeRTD))
		}
	}
	return names
}

func readFile(path string) ([]byte, error) {
	value := storage().Call("getItem", storageKey(path))
	if value.IsNull() {
		return nil, os.ErrNotExist
	}
	return base64.StdEncoding.DecodeString(value.String())
}

func writeFile(path string, data []byte) (err error) {
	defer func() {
		if caught := recover(); caught != nil {
			err = fmt.Errorf("write saved game: %v", caught)
		}
	}()
	storage().Call("setItem", storageKey(path), base64.StdEncoding.EncodeToString(data))
	return nil
}
