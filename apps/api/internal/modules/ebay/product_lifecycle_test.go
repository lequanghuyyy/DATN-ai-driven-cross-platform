package ebay

import "testing"

func TestValidPublicImageURLRejectsNonPublicHosts(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{name: "public https host", url: "https://cdn.example.com/item.jpg", want: true},
		{name: "http", url: "http://cdn.example.com/item.jpg"},
		{name: "localhost", url: "https://localhost/item.jpg"},
		{name: "loopback ip", url: "https://127.0.0.1/item.jpg"},
		{name: "private ip", url: "https://192.168.1.8/item.jpg"},
		{name: "link local ip", url: "https://169.254.10.2/item.jpg"},
		{name: "reserved test domain", url: "https://images.example.test/item.jpg"},
		{name: "nonstandard port", url: "https://cdn.example.com:8443/item.jpg"},
		{name: "embedded credentials", url: "https://seller:secret@cdn.example.com/item.jpg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validPublicImageURL(tt.url); got != tt.want {
				t.Fatalf("validPublicImageURL(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}
