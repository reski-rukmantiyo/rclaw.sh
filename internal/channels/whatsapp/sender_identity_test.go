package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestNormalizeSenderJID(t *testing.T) {
	tests := []struct {
		name string
		info types.MessageInfo
		want string
	}{
		{
			name: "LID with device suffix",
			info: types.MessageInfo{MessageSource: types.MessageSource{
				Sender: types.JID{User: "13142650319016", Device: 18, Server: types.HiddenUserServer},
			}},
			want: "13142650319016@lid",
		},
		{
			name: "phone JID with device suffix",
			info: types.MessageInfo{MessageSource: types.MessageSource{
				Sender: types.JID{User: "6281511488487", Device: 79, Server: types.DefaultUserServer},
			}},
			want: "6281511488487@s.whatsapp.net",
		},
		{
			name: "bare phone JID unchanged",
			info: types.MessageInfo{MessageSource: types.MessageSource{
				Sender: types.JID{User: "6281511488487", Server: types.DefaultUserServer},
			}},
			want: "6281511488487@s.whatsapp.net",
		},
		{
			name: "LID addressing swaps to phone alt and drops its device",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{
					Sender:         types.JID{User: "141089709252847", Device: 78, Server: types.HiddenUserServer},
					SenderAlt:      types.JID{User: "6281511488487", Device: 78, Server: types.DefaultUserServer},
					AddressingMode: types.AddressingModeLID,
				},
			},
			want: "6281511488487@s.whatsapp.net",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeSenderJID(tt.info).String(); got != tt.want {
				t.Errorf("normalizeSenderJID() = %q, want %q", got, tt.want)
			}
		})
	}
}
