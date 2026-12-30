package configs

import (
	"reflect"
	"testing"
)

func TestNewNacosConfig(t *testing.T) {
	type args struct {
		path string
	}
	tests := []struct {
		name string
		args args
		want NacosConfig
	}{
		{
			"test1",
			args{path: "config-example.yaml"},
			NacosConfig{
				IpAddr:      "127.0.0.1",
				Port:        8848,
				Namespaceid: "im",
				Group:       "dev",
				DataId:      "app",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewNacosConfig(tt.args.path); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("NewNacosConfig() = %v, want %v", got, tt.want)
			}
		})
	}
}
