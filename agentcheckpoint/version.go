package checkpoint

// CurrentSchemaVersion 是本实现支持的检查点结构版本。
const CurrentSchemaVersion = 1

// ErrIncompatibleVersion 在检查点版本不受支持时由调用方使用。
type ErrIncompatibleVersion struct {
	Got      int
	Expected int
}

func (e ErrIncompatibleVersion) Error() string {
	return "checkpoint schema version incompatible: got " +
		itoa(e.Got) + ", expected " + itoa(e.Expected)
}

// CheckVersion 校验检查点版本是否受支持。
func CheckVersion(version int) error {
	if version != CurrentSchemaVersion {
		return ErrIncompatibleVersion{Got: version, Expected: CurrentSchemaVersion}
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	negative := n < 0
	if negative {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
