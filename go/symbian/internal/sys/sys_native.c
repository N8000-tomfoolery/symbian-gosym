//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only (it links before it writes the IR that gosym uses). The EXE gets
 * the real functions from gosym/runtime/symrt.cpp. */
#define W __attribute__((weak))
W int gs_req_poll(int id) { (void)id; return -5; }
W int gs_req_outlen(int id, int i) { (void)id; (void)i; return -5; }
W void gs_req_release(int id) { (void)id; }
W void gs_req_cancel(int id) { (void)id; }
W unsigned gs_own_sid(void) { return 0; }
W int gs_prop_define(unsigned c, unsigned k, int t, int r) { (void)c; (void)k; (void)t; (void)r; return -5; }
W int gs_prop_delete(unsigned c, unsigned k) { (void)c; (void)k; return -5; }
W int gs_prop_set_int(unsigned c, unsigned k, int v) { (void)c; (void)k; (void)v; return -5; }
W int gs_prop_get_int(unsigned c, unsigned k, int *v) { (void)c; (void)k; (void)v; return -5; }
W int gs_prop_set_bytes(unsigned c, unsigned k, const void *p, int l) { (void)c; (void)k; (void)p; (void)l; return -5; }
W int gs_prop_get_bytes(unsigned c, unsigned k, void *p, int m) { (void)c; (void)k; (void)p; (void)m; return -5; }
W int gs_prop_attach(unsigned c, unsigned k) { (void)c; (void)k; return -5; }
W int gs_prop_subscribe(int h) { (void)h; return -5; }
W void gs_prop_close(int h) { (void)h; }
W int gs_srv_start(const char *n, int l) { (void)n; (void)l; return -5; }
W int gs_srv_next(int id, int *s, int *f, int *sl) { (void)id; (void)s; (void)f; (void)sl; return -5; }
W int gs_msg_int(int s, int i) { (void)s; (void)i; return 0; }
W int gs_msg_deslen(int s, int i) { (void)s; (void)i; return -5; }
W int gs_msg_desmax(int s, int i) { (void)s; (void)i; return -5; }
W int gs_msg_read(int s, int i, void *b, int m, int o) { (void)s; (void)i; (void)b; (void)m; (void)o; return -5; }
W int gs_msg_write(int s, int i, const void *b, int l, int o) { (void)s; (void)i; (void)b; (void)l; (void)o; return -5; }
W int gs_msg_write_int(int s, int i, int v) { (void)s; (void)i; (void)v; return -5; }
W unsigned gs_msg_client_sid(int s) { (void)s; return 0; }
W int gs_msg_has_cap(int s, int c) { (void)s; (void)c; return 0; }
W void gs_msg_complete(int s, int c) { (void)s; (void)c; }
W void gs_msg_drop(int s) { (void)s; }
W int gs_ses_connect(const char *n, int l, int a, int b, int c, int s) { (void)n; (void)l; (void)a; (void)b; (void)c; (void)s; return -5; }
W void gs_ses_close(int h) { (void)h; }
W int gs_ses_call(int h, int f, const int *k, const int *v, const unsigned *p, const int *l) { (void)h; (void)f; (void)k; (void)v; (void)p; (void)l; return -5; }
W int gs_proc_start(const char *e, int el, const char *a, int al) { (void)e; (void)el; (void)a; (void)al; return -5; }
W void gs_proc_rendezvous(int e) { (void)e; }
W int gs_proc_rec_size(void) { return 0; }
W unsigned gs_wakeups(void) { return 0; }
W int gs_proc_list(void *b, int m) { (void)b; (void)m; return -5; }
W unsigned gs_own_pid(void) { return 0; }
W int gs_ui_call(int o, int a, const void *p, int l, void *u, int m) { (void)o; (void)a; (void)p; (void)l; (void)u; (void)m; return -5; }
W int gs_ui_poll(int i) { (void)i; return -5; }
W void gs_ui_release(int i) { (void)i; }
W int gs_ui_next(int *k, int *i, int *x) { (void)k; (void)i; (void)x; return -5; }
W int gs_cbs_open(const char *t, int l) { (void)t; (void)l; return -5; }
W int gs_cbs_start(void) { return -5; }
W int gs_cbs_take(void *o, int m, int *f) { (void)o; (void)m; *f = 0; return 0; }
W void gs_cbs_cancel(void) {}
W void gs_cbs_close(void) {}
