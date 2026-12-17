package sales

import "testing"

func TestFieldKey(t *testing.T) {
	cases := []struct{ label, want string }{
		{"UTM Source", "utm_source"},
		{"Страна (workshop online)", "strana_workshop_online"},
		{"Должность (workshop online)", "dolzhnost_workshop_online"},
		{"Хосты/VM на VMware (workshop)", "khosty_vm_na_vmware_workshop"},
		{"Щука, цапля, чай, шум", "shchuka_tsaplya_chay_shum"},
		{"Объём, съезд, ёж, эхо, юла", "obem_sezd_ezh_ekho_yula"},
		{"Kurstermin-Präferenz (DE)", "kurstermin_praeferenz_de"},
		{"Größe, Übung, schön", "groesse_uebung_schoen"},
		{"CM What should the speaker address in the Q&amp;A?", "cm_what_should_the_speaker_address_in_th"},
		{"!!!", "field"},
		{"日本", "field"},
	}
	for _, c := range cases {
		if got := FieldKey(c.label); got != c.want {
			t.Errorf("FieldKey(%q) = %q, want %q", c.label, got, c.want)
		}
	}
}
