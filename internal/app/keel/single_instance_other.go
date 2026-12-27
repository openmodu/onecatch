//go:build !unix

package keeldesktop

type singleInstance struct{}

func acquireSingleInstance(string) (*singleInstance, bool, error) { return nil, false, nil }
func (*singleInstance) setHandler(func(string))                   {}
func (*singleInstance) Close() error                              { return nil }
