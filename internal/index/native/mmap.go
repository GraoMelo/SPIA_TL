package native

import (
	"os"

	mmap "github.com/edsrzf/mmap-go"
)

type mappedFile struct {
	data mmap.MMap
	f    *os.File
}

func mapRO(path string) (*mappedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if fi.Size() == 0 {
		f.Close()
		return &mappedFile{}, nil
	}
	data, err := mmap.Map(f, mmap.RDONLY, 0)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &mappedFile{data: data, f: f}, nil
}

func (m *mappedFile) unmap() error {
	if m == nil {
		return nil
	}
	var err error
	if m.data != nil {
		err = m.data.Unmap()
		m.data = nil
	}
	if m.f != nil {
		err2 := m.f.Close()
		m.f = nil
		if err == nil {
			err = err2
		}
	}
	return err
}
