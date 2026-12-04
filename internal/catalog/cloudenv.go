package catalog

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// cloudEnvID is what a Claude Code cloud environment id looks like.
var cloudEnvID = regexp.MustCompile(`^env_[A-Za-z0-9]+$`)

// LoadCloudEnvironments reads the cloud_environments block of
// ~/.jitso/jitso.yaml under home: the owner's default cloud environment per
// repository, keyed by the absolute path of the primary checkout. Nothing
// else of the file is read. A missing file, no home or no block is no
// default; the result maps cleaned paths to ids. An invalid block is an Env
// failure (exit 3) that names the problem.
func LoadCloudEnvironments(home string) (map[string]string, error) {
	if home == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(home, ".jitso", "jitso.yaml"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, userInvalid(err.Error())
	}
	raw, err := decodeYAML(data)
	if err != nil {
		// Every user-layer command reports the decoder's message; a launch
		// has no default to read from a file it cannot parse.
		return nil, nil
	}
	m, ok := raw.(*Map)
	if !ok {
		return nil, nil
	}
	v, present := m.Get("cloud_environments")
	if !present || v == nil {
		return nil, nil
	}
	block, ok := v.(*Map)
	if !ok {
		return nil, userInvalid("cloud_environments must be a mapping of absolute repository path to environment id")
	}
	out := map[string]string{}
	for _, key := range block.Keys() {
		if !filepath.IsAbs(key) {
			return nil, userInvalid("cloud_environments." + key + ": the key must be an absolute path")
		}
		id, ok := block.Value(key).(string)
		if !ok || !cloudEnvID.MatchString(id) {
			return nil, userInvalid("cloud_environments." + key + " must be an environment id like env_<id>")
		}
		out[filepath.Clean(key)] = id
	}
	return out, nil
}
