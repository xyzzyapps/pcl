package builtins

import (
	"pcl/pkg/interp"
)

// RegisterAll installs the same builtins PCL and the standalone p binary share.
func RegisterAll(in *interp.Interpreter) {
	if in == nil {
		return
	}
	RegisterCoreBuiltins(in)
	RegisterShellBuiltins(in)
	RegisterAIBuiltins(in)
	RegisterFFIBuiltins(in)
}

// LoadConfigFile evaluates a PCL config script into in.
// If path is empty, uses config.pcl in the cwd, else ~/.pclrc (same as PCL).
// Returns the path that was read (empty if none) and any read/eval error.
func LoadConfigFile(in *interp.Interpreter, path string) (string, error) {
	if in == nil || in.Services == nil {
		return "", nil
	}
	if path == "" && in.Services.Config() != nil {
		path = in.Services.Config().FindDefaultConfigFile()
	}
	if path == "" {
		return "", nil
	}
	data, err := in.Services.FS().ReadFile(path)
	if err != nil {
		return path, err
	}
	_, err = in.Eval(string(data))
	return path, err
}
