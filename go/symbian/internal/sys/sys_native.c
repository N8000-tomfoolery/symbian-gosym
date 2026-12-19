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
W int gs_srv_start_sharing(const char *n, int l, int s) { (void)n; (void)l; (void)s; return -5; }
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
W int gs_proc_kill(const char *p, int pl, int r) { (void)p; (void)pl; (void)r; return -5; }
W int gs_proc_spawn(const char *e, int el, const char *a, int al) { (void)e; (void)el; (void)a; (void)al; return -5; }
W void *gs_backup_start(int f, int *e) { (void)f; *e = -5; return 0; }
W int gs_backup_end(void *o, int f, int a) { (void)o; (void)f; (void)a; return -5; }
W int gs_backup_running(void) { return -5; }
W int gs_fs_start(int o, const char *n, int l, const char *e, int el, int d, int a, int b, char *out, int om, long long *s, unsigned *u, int *i) { (void)o; (void)n; (void)l; (void)e; (void)el; (void)d; (void)a; (void)b; (void)out; (void)om; (void)s; (void)u; (void)i; return -5; }
W int gs_proc_run(const char *e, int el, const char *a, int al, int *t, int *r) { (void)e; (void)el; (void)a; (void)al; (void)t; (void)r; return -5; }
W int gs_proc_find(const char *p, int pl, char *o, int m) { (void)p; (void)pl; (void)o; (void)m; return 0; }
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
W int gs_vibra_start(int m, int i) { (void)m; (void)i; return -5; }
W int gs_vibra_stop(void) { return -5; }
W int gs_vibra_enabled(void) { return -5; }
W int gs_light(int t, int m, int d, int i, int a, int b) { (void)t; (void)m; (void)d; (void)i; (void)a; (void)b; return -5; }
W int gs_snd_settings(int v, int p, int f) { (void)v; (void)p; (void)f; return -5; }
W int gs_snd_tone(int a, int b, int u, int r, int s) { (void)a; (void)b; (void)u; (void)r; (void)s; return -5; }
W int gs_snd_file(const char *p, int l, int r, int s) { (void)p; (void)l; (void)r; (void)s; return -5; }
W int gs_snd_data(const void *d, int l, int r, int s) { (void)d; (void)l; (void)r; (void)s; return -5; }
W int gs_snd_state(int *r) { *r = -5; return 0; }
W void gs_snd_stop(void) {}
W int gs_und_rec_size(void) { return 0; }
W int gs_und_open(void) { return -5; }
W int gs_und_start(void) { return -5; }
W int gs_und_take(void *o, int m) { (void)o; (void)m; return -5; }
W void gs_und_cancel(void) {}
W void gs_und_close(void) {}
W int gs_cm_open(void) { return -5; }
W int gs_cm_watch(void) { return -5; }
W int gs_cm_next(unsigned *o) { (void)o; return 0; }
W unsigned gs_cm_dropped(void) { return 0; }
W int gs_cm_count(void) { return -5; }
W int gs_cm_info(unsigned x, unsigned *i, unsigned *s) { (void)x; *i = 0; *s = 0; return -5; }
W int gs_cm_get(int k, unsigned c, unsigned s, unsigned a) { (void)k; (void)c; (void)s; (void)a; return -5; }
W int gs_cm_take(int *v, void *b, int m) { (void)b; (void)m; *v = 0; return 0; }
W int gs_cm_set_uint(unsigned c, unsigned s, unsigned a, unsigned v) { (void)c; (void)s; (void)a; (void)v; return -5; }
W void gs_cm_cancel(void) {}
W void gs_cm_close(void) {}
W int gs_tel_open(void) { return -5; }
W int gs_tel_start(int s) { (void)s; return -5; }
W int gs_tel_take(int s, int *w, void *b, int m) { (void)s; (void)w; (void)b; (void)m; return 0; }
W void gs_tel_cancel(int s) { (void)s; }
W int gs_gnote_show(int t, int o, const char *x, int l) { (void)t; (void)o; (void)x; (void)l; return -5; }
W int gs_gnote_cancel(int id) { (void)id; return -5; }
W int gs_gquery_start(const char *h, int hl, const char *t, int tl, int s, int o) { (void)h; (void)hl; (void)t; (void)tl; (void)s; (void)o; return -5; }
W int gs_gquery_req(int q) { (void)q; return -5; }
W void gs_gquery_cancel(int q) { (void)q; }
W void gs_gquery_free(int q) { (void)q; }
W int gs_gquery_key(int c) { (void)c; return 0; }
W int gs_ui_background(void) { return 0; }
W int gs_ws_wake(int i) { (void)i; return 0; }
W int gs_ws_screen(int *w, int *h) { *w = 0; *h = 0; return -5; }
W int gs_ws_shot(void *b, int m, int *w, int *h) { (void)b; (void)m; *w = 0; *h = 0; return -5; }
W int gs_ws_raw(int k, int a, int b) { (void)k; (void)a; (void)b; return -5; }
W int gs_ws_char(int c) { (void)c; return -5; }
W int gs_ws_focus(void) { return -5; }
W int gs_ws_groups(int *i, int m) { (void)i; (void)m; return -5; }
W int gs_ws_group_name(int id, char *o, int m) { (void)id; (void)o; (void)m; return -5; }
W int gs_app_list(char *o, int m) { (void)o; (void)m; return -5; }
W int gs_app_start(unsigned u, const char *a, int l) { (void)u; (void)a; (void)l; return -5; }
W int gs_app_task(unsigned u, int op) { (void)u; (void)op; return -5; }
