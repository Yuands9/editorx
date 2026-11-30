package editor

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

func fixedRuntimeVolumes() []string {
	mask, _, _ := editorKernel.NewProc("GetLogicalDrives").Call()
	driveType := editorKernel.NewProc("GetDriveTypeW")
	var paths []string
	for letter := byte('A'); letter <= 'Z'; letter++ {
		if mask&(1<<(letter-'A')) == 0 {
			continue
		}
		path := string(letter) + ":\\"
		wide, _ := syscall.UTF16PtrFromString(path)
		kind, _, _ := driveType.Call(uintptr(unsafe.Pointer(wide)))
		if kind == 3 { // DRIVE_FIXED
			paths = append(paths, path)
		}
	}
	return paths
}

func registeredIDERuntimes(kind string) []string {
	var result []string
	for _, hive := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		for _, view := range []uint32{syscall.KEY_WOW64_64KEY, syscall.KEY_WOW64_32KEY} {
			keys := func(path string) syscall.Handle {
				name, _ := syscall.UTF16PtrFromString(path)
				var key syscall.Handle
				_ = syscall.RegOpenKeyEx(hive, name, 0, syscall.KEY_READ|view, &key)
				return key
			}
			switch kind {
			case "Python":
				const base = `SOFTWARE\Python`
				for _, owner := range runtimeRegistryChildren(keys(base)) {
					path := base + `\` + owner
					for _, tag := range runtimeRegistryChildren(keys(path)) {
						key := keys(path + `\` + tag + `\InstallPath`)
						fallback := runtimeRegistryString(key, "")
						executable := runtimeRegistryString(key, "ExecutablePath")
						if key != 0 {
							syscall.RegCloseKey(key)
						}
						result = append(result, firstRuntimePath(executable, filepath.Join(fallback, "python.exe")))
					}
				}
			case "JDK":
				for _, base := range []string{`SOFTWARE\JavaSoft\JDK`, `SOFTWARE\JavaSoft\Java Development Kit`} {
					for _, version := range runtimeRegistryChildren(keys(base)) {
						key := keys(base + `\` + version)
						result = append(result, runtimeRegistryString(key, "JavaHome"))
						if key != 0 {
							syscall.RegCloseKey(key)
						}
					}
				}
			}
		}
	}
	return result
}

func runtimeRegistryChildren(key syscall.Handle) []string {
	if key == 0 {
		return nil
	}
	defer syscall.RegCloseKey(key)
	var children []string
	var name [256]uint16
	for i := uint32(0); i < 128; i++ {
		size := uint32(len(name))
		if err := syscall.RegEnumKeyEx(key, i, &name[0], &size, nil, nil, nil, nil); err != nil {
			break
		}
		children = append(children, syscall.UTF16ToString(name[:size]))
	}
	return children
}

func runtimeRegistryString(key syscall.Handle, name string) string {
	if key == 0 {
		return ""
	}
	valueName, _ := syscall.UTF16PtrFromString(name)
	var data [1024]uint16
	length, typ := uint32(len(data)*2), uint32(0)
	if err := syscall.RegQueryValueEx(key, valueName, nil, &typ, (*byte)(unsafe.Pointer(&data[0])), &length); err != nil ||
		(typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ) {
		return ""
	}
	value := syscall.UTF16ToString(data[:length/2])
	if typ == syscall.REG_EXPAND_SZ {
		for i := 0; i < len(value); i++ {
			if value[i] != '%' {
				continue
			}
			for end := i + 1; end < len(value); end++ {
				if value[end] == '%' {
					if expanded, ok := os.LookupEnv(value[i+1 : end]); ok {
						value = value[:i] + expanded + value[end+1:]
						i += len(expanded) - 1
					}
					break
				}
			}
		}
	}
	return value
}
