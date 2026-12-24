//go:build !windows

package nics

type TetherInfo struct {
	Name       string
	Index      int
	Desc       string
	IP         string
	Gateway    string
	Subnet     string
	Conflicted bool
	Optimized  bool
}

func DetectTethers() ([]TetherInfo, error) {
	return nil, nil
}

func DeconflictTethers() ([]string, error) {
	return nil, nil
}

func RestoreTethers() {
}
