package ui

import "testing"

// The lines of runtime/uiglue.cpp's TGsDescribe for an app with a two-row list, the Options menu open and a text
// query: the parser must give the rows with their rectangles, the menu and the dialog, with escapes undone.
func TestParseScreen(t *testing.T) {
	text := "app\te5800ac3\n" +
		"title\tHome\\tAssistant\n" +
		"softkey\tleft\t3000\tOptions\t0\t600\t180\t40\n" +
		"softkey\tright\t3009\tExit\t-1\t-1\t-1\t-1\n" +
		"view\tlist\n" +
		"list\tmain\t2\t1\t0\t1\n" +
		"row\tmain\t0\t0\t60\t360\t60\tKitchen light\ton\n" +
		"row\tmain\t1\t-1\t-1\t-1\t-1\tA \\\\ B\\nC\t\n" +
		"menu\t0\n" +
		"mitem\t0\t3\tRefresh\n" +
		"mitem\t1\t-1\tExit\n" +
		"dialog\tsecret\tPassword\n" +
		"edit\t***"
	sc, err := ParseScreen(text)
	if err != nil {
		t.Fatal(err)
	}
	if sc.App != 0xe5800ac3 || sc.Title != "Home\tAssistant" || sc.View != "list" {
		t.Fatalf("header: %+v", sc)
	}
	if len(sc.Softkeys) != 2 || sc.Softkeys[0].Label != "Options" || sc.Softkeys[0].Rect != (Rect{0, 600, 180, 40}) ||
		sc.Softkeys[1].Rect.W != 0 {
		t.Fatalf("softkeys: %+v", sc.Softkeys)
	}
	l := sc.List
	if l == nil || l.Count != 2 || l.Current != 1 || len(l.Rows) != 2 || l.Rows[0].Text != "Kitchen light" ||
		l.Rows[0].Detail != "on" || l.Rows[0].Rect.H != 60 || l.Rows[1].Text != "A \\ B\nC" || l.Rows[1].Rect.W != 0 {
		t.Fatalf("list: %+v", l)
	}
	if sc.Menu == nil || len(sc.Menu.Items) != 2 || sc.Menu.Items[0].ID != 3 || sc.Menu.Items[1].ID != -1 {
		t.Fatalf("menu: %+v", sc.Menu)
	}
	if sc.Dialog == nil || sc.Dialog.Kind != "secret" || sc.Dialog.Prompt != "Password" || sc.Dialog.Edit != "***" {
		t.Fatalf("dialog: %+v", sc.Dialog)
	}
}
