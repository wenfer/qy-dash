package supervisor

import (
	"os"
	"strings"
)

// EnvConfig specifies variables required to build a stripped plugin environment.
type EnvConfig struct {
	PluginID   string
	SocketPath string
	Token      string
	DataDir    string
	CustomEnv  map[string]string
}

// SafeInheritedEnvKeys defines host OS environment variables that are safe to inherit.
var SafeInheritedEnvKeys = []string{
	"PATH",
	"HOME",
	"TMPDIR",
	"TEMP",
	"USER",
	"LOGNAME",
	"LANG",
	"LC_ALL",
	"SYSTEMROOT",
	"WINDIR",
}

// BuildStrippedEnv constructs an isolated environment slice containing only whitelisted host
// variables and dedicated QY_PLUGIN_* parameters, stripping host secrets.
func BuildStrippedEnv(cfg EnvConfig) []string {
	env := make([]string, 0, len(SafeInheritedEnvKeys)+8)

	// 1. Inherit safe OS variables only
	for _, key := range SafeInheritedEnvKeys {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}

	// 2. Inject dedicated plugin communication variables
	env = append(env,
		"QY_PLUGIN_ID="+cfg.PluginID,
		"QY_PLUGIN_SOCKET="+cfg.SocketPath,
		"QY_PLUGIN_TOKEN="+cfg.Token,
		"QY_PLUGIN_DATA_DIR="+cfg.DataDir,
	)

	// 3. Inject explicit custom environment overrides
	for k, v := range cfg.CustomEnv {
		k = strings.TrimSpace(k)
		// Disallow overwriting core plugin parameters or injecting host secrets
		if strings.HasPrefix(k, "QY_PLUGIN_") || strings.EqualFold(k, "SECRET") || strings.EqualFold(k, "ADMIN_PASS") {
			continue
		}
		env = append(env, k+"="+v)
	}

	return env
}
