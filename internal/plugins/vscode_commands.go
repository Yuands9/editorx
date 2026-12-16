package plugins

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"
)

func addVSXCommands(pkg *Package, read func(string, int64) ([]byte, error), manifest vsxManifest) bool {
	entry := manifest.Browser
	if entry == "" {
		entry = manifest.Main
	}
	if entry == "" {
		return false
	}
	code, err := read(entry, MaxTextBytes/2)
	if err != nil && path.Ext(entry) == "" {
		code, err = read(entry+".js", MaxTextBytes/2)
	}
	if err != nil {
		return false
	}
	commandNames := make(map[string]string)
	for _, command := range manifest.Contributes.Commands {
		if len(commandNames) == 12 {
			break
		}
		if command.Command == "" || strings.TrimSpace(command.Title) == "" || len(command.Title) > 120 {
			continue
		}
		id := "command-" + strconv.Itoa(len(commandNames)+1)
		commandNames[id] = command.Command
		pkg.Manifest.Commands = append(pkg.Manifest.Commands, Command{id, command.Title, "extension.js"})
	}
	if len(commandNames) == 0 {
		return false
	}
	type configuration struct {
		Properties map[string]struct{ Default json.RawMessage }
	}
	var configs []configuration
	if len(manifest.Contributes.Configuration) != 0 && manifest.Contributes.Configuration[0] == '{' {
		configs = make([]configuration, 1)
		_ = json.Unmarshal(manifest.Contributes.Configuration, &configs[0])
	} else {
		_ = json.Unmarshal(manifest.Contributes.Configuration, &configs)
	}
	defaults := make(map[string]json.RawMessage)
	for _, config := range configs {
		for _, key := range sortedKeys(config.Properties) {
			value := config.Properties[key].Default
			if len(defaults) < 100 && len(key) <= 100 && len(value) > 0 && len(value) <= 512 {
				defaults[key] = value
			}
		}
	}
	body, _ := json.Marshal(string(code))
	names, _ := json.Marshal(commandNames)
	settings, _ := json.Marshal(defaults)
	script := "const source = " + string(body) + ";\nconst commandNames = " + string(names) + ";\nconst defaults = " + string(settings) + ";\n" + selectionCommandHost
	if len(script) > MaxTextBytes {
		return false
	}
	pkg.Scripts["extension.js"] = script
	return true
}

// The extension sees a document containing just the selection. It can edit
// that document synchronously or through a settled Promise.
const selectionCommandHost = `
async function run(input) {
  const handlers = new Map();
  let result = input.selection;
  let lines = result.split("\n");
  class Position {
    constructor(line, character) { this.line = line; this.character = character; }
  }
  class Range {
    constructor(start, end, endLine, endCharacter) {
      if (typeof start === "number") {
        this.start = new Position(start, end);
        this.end = new Position(endLine, endCharacter);
      } else {
        this.start = start;
        this.end = end;
      }
    }
  }
  function currentSelection() {
    const selection = new Range(0, 0, lines.length - 1, lines[lines.length - 1].replace(/\r$/, "").length);
    selection.anchor = selection.start;
    selection.active = selection.end;
    selection.isEmpty = result.length === 0;
    selection.isSingleLine = lines.length === 1;
    return selection;
  }
  function offset(position) {
    if (!position || !Number.isInteger(position.line) || !Number.isInteger(position.character) ||
        position.line < 0 || position.line >= lines.length || position.character < 0 ||
        position.character > lines[position.line].replace(/\r$/, "").length) {
      throw new Error("Edit outside the selection");
    }
    let index = position.character;
    for (let line = 0; line < position.line; line++) index += lines[line].length + 1;
    return index;
  }
  function addEdit(edits, range, value) {
    const start = offset(range.start), end = offset(range.end);
    if (end < start || typeof value !== "string") throw new Error("Invalid selection edit");
    edits.push({start, end, value});
  }
  const editor = {
    get selection() { return currentSelection(); },
    get selections() { return [currentSelection()]; },
    document: {
      languageId:"plaintext", get lineCount() { return lines.length; },
      lineAt(line) {
        if (typeof line === "object" && line !== null) line = line.line;
        if (!Number.isInteger(line) || line < 0 || line >= lines.length) throw new Error("Line outside the selection");
        const text = lines[line].replace(/\r$/, "");
        return {text, lineNumber:line, range:new Range(line, 0, line, text.length),
          firstNonWhitespaceCharacterIndex:text.length - text.trimStart().length, isEmptyOrWhitespace:text.trim().length === 0};
      },
      getText(range) { return range ? result.slice(offset(range.start), offset(range.end)) : result; }
    },
    async edit(callback) {
      const edits = [];
      callback({
        replace: (range, value) => addEdit(edits, range, value),
        insert: (position, value) => addEdit(edits, new Range(position, position), value),
        delete: range => addEdit(edits, range, "")
      });
      let end = result.length;
      for (const edit of edits.sort((a,b) => b.start - a.start)) {
        if (edit.end > end) throw new Error("Overlapping selection edits");
        result = result.slice(0, edit.start) + edit.value + result.slice(edit.end);
        end = edit.start;
      }
      lines = result.split("\n");
      return true;
    }
  };
  const register = (id, command) => {
    handlers.set(id, command);
    return {dispose() { handlers.delete(id); }};
  };
  const vscode = {
    Position, Range,
    window:{activeTextEditor:editor, showInformationMessage:async () => undefined},
    commands:{
      registerCommand:register,
      registerTextEditorCommand:(id, command) => register(id, () => editor.edit(edit => command(editor, edit)))
    },
    workspace:{getConfiguration:(section) => ({get:(key, fallback) => {
      const name = section ? section + "." + key : key;
      return Object.prototype.hasOwnProperty.call(defaults, name) ? defaults[name] : fallback;
    }})}
  };
  const module = {exports:{}};
  const require = name => {
    if (name === "vscode") return vscode;
    throw new Error("Unsupported extension module: " + name);
  };
  new Function("require", "module", "exports", source)(require, module, module.exports);
  await module.exports.activate({subscriptions:[]});
  const command = handlers.get(commandNames[input.command]);
  if (!command) throw new Error("Extension did not register this command");
  await command();
  return result;
}
`
