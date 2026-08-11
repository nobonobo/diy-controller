package utils

func Map(in_min, in_max, out_min, out_max int32) func(x int32) int32 {
	return func(x int32) int32 {
		return int32(int64(x-in_min)*int64(out_max-out_min)/int64(in_max-in_min)) + out_min
	}
}

func Limit(min, max int32) func(x int32) int32 {
	return func(x int32) int32 {
		switch {
		case x > max:
			return max
		case x < min:
			return min
		}
		return x
	}
}

func Abs[T int | int8 | int16 | int32 | int64 | float32 | float64](s T) T {
	if s < 0 {
		return -s
	}
	return s
}

type Number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64
}

type AVG[T Number] struct {
	window int
	values []T
	sum    float64
	pos    int
	count  int
}

func NewAVG[T Number](window int) *AVG[T] {
	if window <= 0 {
		panic("window must be > 0")
	}
	return &AVG[T]{
		window: window,
		values: make([]T, window),
	}
}

func (m *AVG[T]) Add(v T) {
	if m.count < m.window {
		m.values[m.pos] = v
		m.sum += float64(v)
		m.count++
		m.pos = (m.pos + 1) % m.window
		return
	}

	old := m.values[m.pos]
	m.values[m.pos] = v
	m.sum += float64(v) - float64(old)
	m.pos = (m.pos + 1) % m.window
}

func (m *AVG[T]) Avg() float64 {
	if m.count == 0 {
		return 0
	}
	return m.sum / float64(m.count)
}

func (m *AVG[T]) Count() int {
	return m.count
}

func (m *AVG[T]) Window() int {
	return m.window
}

// Auto Min/Max
type AutoMinMax struct {
	min, max   int32
	diff       int32
	omin, omax int32
	avg        *AVG[int32]
}

func NewAutoMinMax(window int, diff, out_min, out_max int32) *AutoMinMax {
	return &AutoMinMax{
		min:  1<<31 - 1,
		max:  -(1 << 31),
		diff: diff,
		omin: out_min,
		omax: out_max,
		avg:  NewAVG[int32](window),
	}
}

func (m *AutoMinMax) Add(v int32) {
	m.avg.Add(v)
	v = int32(m.avg.Avg())
	if v > m.max {
		m.max = v
	}
	if v < m.min {
		m.min = v
	}
}

func (m *AutoMinMax) Min() int32 {
	return m.min
}

func (m *AutoMinMax) Max() int32 {
	return m.max
}

func (m *AutoMinMax) Avg() int32 {
	return int32(m.avg.Avg())
}

func (m *AutoMinMax) Map() int32 {
	if m.max-m.min <= m.diff {
		return m.omin
	}
	x := int32(m.avg.Avg())
	return int32(int64(x-m.min)*int64(m.omax-m.omin)/int64(m.max-m.min)) + m.omin
}

func (m *AutoMinMax) Reset() {
	m.min = 1<<31 - 1
	m.max = -(1 << 31)
	m.avg = NewAVG[int32](m.avg.Window())
}
