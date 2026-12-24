package main

import (
	"fmt"
	"os"
	"strings"

	"faster-net/internal/hotspot"
)

func cmdHotspot(args []string) {
	sub := "status"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}

	switch sub {
	case "status":
		st, err := hotspot.GetStatus(true)
		if err != nil {
			die(err)
		}
		if !st.Supported {
			fmt.Printf("Mobile Hotspot: Not supported on this device (%s)\n", st.Error)
			return
		}
		fmt.Printf("Mobile Hotspot: %s\n", st.State)
		if st.SSID != "" {
			fmt.Printf("  Network Name (SSID): %s\n", st.SSID)
		}
		if st.Passphrase != "" {
			fmt.Printf("  Password:            %s\n", st.Passphrase)
		}
		if st.Band != "" {
			fmt.Printf("  Band:                %s\n", st.Band)
		}
		fmt.Printf("  Sharing From:        %s\n", st.ProfileName)
		fmt.Printf("  Connected Clients:   %d (max %d)\n", st.ClientCount, st.MaxClients)
		if strings.EqualFold(st.ProfileName, "faster-net") {
			fmt.Println("  ⚡ Status: Multi-WAN Aggregation BONDED (Connected phones receive combined speeds)")
		} else {
			fmt.Println("  ⚠️ Status: Unbonded. Run 'faster-net hotspot bond' to share combined speeds.")
		}

	case "bond":
		fmt.Println("Bonding Mobile Hotspot to FasterNet (faster-net virtual adapter)...")
		st, err := hotspot.Bond()
		if err != nil {
			die(err)
		}
		if !st.Success {
			fmt.Printf("Failed: %s\n", st.Error)
			os.Exit(1)
		}
		fmt.Printf("✅ Mobile Hotspot is now BONDED to FasterNet!\n")
		fmt.Printf("  Sharing From: %s\n", st.ProfileName)
		fmt.Printf("  Status:       %s\n", st.State)
		fmt.Printf("  SSID:         %s\n", st.SSID)
		fmt.Println("  Any phone or tablet connecting to this hotspot will automatically download at combined multi-WAN speeds!")

	case "on", "start":
		fmt.Println("Starting Mobile Hotspot on faster-net...")
		st, err := hotspot.Start()
		if err != nil {
			die(err)
		}
		fmt.Printf("✅ Mobile Hotspot is ON (sharing from %s)\n", st.ProfileName)

	case "off", "stop":
		fmt.Println("Stopping Mobile Hotspot...")
		st, err := hotspot.Stop()
		if err != nil {
			die(err)
		}
		fmt.Printf("Mobile Hotspot is %s\n", st.State)

	default:
		fmt.Fprintln(os.Stderr, "usage: faster-net hotspot [status|bond|on|off]")
		os.Exit(2)
	}
}
