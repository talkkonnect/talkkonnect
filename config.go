package talkkonnect

import (
	"reflect"
	"sync"
	"sync/atomic"
)

var (
	configInUse atomic.Pointer[ConfigStruct]
	configMu    sync.Mutex // held by who changes the config, not by who reads it
)

func init() { configInUse.Store(&ConfigStruct{}) }

// Config returns the settings in use, which are never changed: changeConfig puts others in
// their place. What has to fit together, such as a list and an index into it, must come from
// one call.
func Config() *ConfigStruct { return configInUse.Load() }

func setConfig(config *ConfigStruct) {
	configMu.Lock()
	defer configMu.Unlock()
	configInUse.Store(config)
}

// changeConfig puts a changed copy of the settings in use. change must not keep the copy, nor
// change the config by another call.
func changeConfig(change func(config *ConfigStruct)) {
	_ = tryChangeConfig(func(config *ConfigStruct) error {
		change(config)
		return nil
	})
}

// tryChangeConfig leaves the settings as they are when change fails.
func tryChangeConfig(change func(config *ConfigStruct) error) error {
	configMu.Lock()
	defer configMu.Unlock()
	config := cloneConfig(configInUse.Load())
	if err := change(config); err != nil {
		return err
	}
	configInUse.Store(config)
	return nil
}

func cloneConfig(config *ConfigStruct) *ConfigStruct {
	clone := *config
	unshare(reflect.ValueOf(&clone).Elem())
	return &clone
}

// unshare gives a copied value lists and pointers of its own.
func unshare(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if field := v.Field(i); field.CanSet() {
				unshare(field)
			}
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			unshare(v.Index(i))
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		list := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(list, v)
		v.Set(list)
		for i := 0; i < v.Len(); i++ {
			unshare(v.Index(i))
		}
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		target := reflect.New(v.Type().Elem())
		target.Elem().Set(v.Elem())
		v.Set(target)
		unshare(target.Elem())
	}
}
