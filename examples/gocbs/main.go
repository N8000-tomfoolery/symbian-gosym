// gocbs: print the cell broadcast messages the phone receives (gosym/symbian/cbs): every topic, or the topics given
// on the command line. Run: ./gosym run examples/gocbs [-- TOPIC...]; in qembian, send a message with
// tools/vnet/vnet.py SESSION cbs --id N TEXT. Arguments "pages" print every raw page too, "once" stops after the
// first message.
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"gosym/symbian"
	"gosym/symbian/cbs"
)

func main() {
	var topics []uint16
	pages, once := false, false
	for _, a := range os.Args[1:] {
		switch a {
		case "pages":
			pages = true
		case "once":
			once = true
		default:
			if n, err := strconv.Atoi(a); err == nil && n >= 0 && n <= 0xFFFF {
				topics = append(topics, uint16(n))
			}
		}
	}
	r, err := cbs.Open(cbs.Options{Topics: topics})
	if err != nil {
		fmt.Println("open:", err)
		os.Exit(1)
	}
	defer r.Close()
	fmt.Println("gocbs: waiting for cell broadcast messages, topics", topicText(topics))
	symbian.Log("gocbs: receiver open")
	for {
		var m cbs.Message
		if pages {
			p, err := r.NextPage(time.Time{})
			if err != nil {
				fmt.Println("receive:", err)
				os.Exit(1)
			}
			fmt.Printf("page id %d serial %04x dcs %02x %d/%d\n", p.ID, p.Serial, p.DCS, p.Number, p.Total)
			continue
		}
		m, err = r.Next(time.Time{})
		if err != nil {
			fmt.Println("receive:", err)
			os.Exit(1)
		}
		kind := ""
		if m.Warning() {
			kind = " WARNING"
		}
		fmt.Printf("message id %d serial %04x (scope %d code %d update %d) lang %q pages %d%s\n%s\n",
			m.ID, m.Serial, m.Scope(), m.Code(), m.Update(), m.Language, m.Pages, kind, m.Text)
		symbian.Log(fmt.Sprintf("gocbs: id %d serial %04x pages %d: %s", m.ID, m.Serial, m.Pages, m.Text))
		if once {
			return
		}
	}
}

func topicText(t []uint16) string {
	if len(t) == 0 {
		return "all"
	}
	return fmt.Sprint(t)
}
