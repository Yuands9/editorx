package installlayout

const Marker = "editorx-installed.txt"
const MarkerHeader = "EditorX Windows installation\n"
const Data = "data"

func WindowsSetupName(arch string) string {
	if arch == "arm64" {
		return "EditorX-Setup-arm64.exe"
	}
	return "EditorX-Setup-x64.exe"
}
