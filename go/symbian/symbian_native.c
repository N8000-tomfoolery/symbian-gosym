//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only (it links before it writes the IR that gosym uses). The EXE
 * gets the real functions from gosym/runtime/e32glue.cpp and gosym/runtime/native.c. Clang does not let C
 * define the __sync builtins by name, hence the asm labels. */
__attribute__((weak)) void gs_log(const void *p, unsigned int n) { (void)p; (void)n; }
__attribute__((weak)) unsigned int gs_ticks_ms(void) { return 0; }
__attribute__((weak)) unsigned int gs_wakeups(void) { return 0; }

unsigned int gs_tas4(volatile unsigned int *p, unsigned int v) __asm__("__sync_lock_test_and_set_4");
unsigned int gs_cas4(volatile unsigned int *p, unsigned int o, unsigned int n) __asm__("__sync_val_compare_and_swap_4");
unsigned int gs_faa4(volatile unsigned int *p, unsigned int v) __asm__("__sync_fetch_and_add_4");
__attribute__((weak)) unsigned int gs_tas4(volatile unsigned int *p, unsigned int v) { unsigned int o = *p; *p = v; return o; }
__attribute__((weak)) unsigned int gs_cas4(volatile unsigned int *p, unsigned int o, unsigned int n) { unsigned int c = *p; if (c == o) *p = n; return c; }
__attribute__((weak)) unsigned int gs_faa4(volatile unsigned int *p, unsigned int v) { unsigned int o = *p; *p = o + v; return o; }

/* net.cpp (networking) */
__attribute__((weak)) int gs_net_poll(int h, int ms) { (void)h; (void)ms; return -5; }
__attribute__((weak)) void gs_net_cancel(int h) { (void)h; }
__attribute__((weak)) int gs_net_start(int iap) { (void)iap; return -5; }
__attribute__((weak)) int gs_net_iap(void) { return 0; }
__attribute__((weak)) int gs_net_stop(void) { return -5; }
__attribute__((weak)) void gs_net_reset(void) {}
__attribute__((weak)) int gs_net_start_on(int n, int iap) { (void)n; (void)iap; return -5; }
__attribute__((weak)) int gs_net_iap_on(int n) { (void)n; return 0; }
__attribute__((weak)) void gs_net_reset_on(int n) { (void)n; }
__attribute__((weak)) int gs_net_stop_on(int n) { (void)n; return -5; }
__attribute__((weak)) int gs_dns_start_on(int n, const char *s, int l) { (void)n; (void)s; (void)l; return -5; }
__attribute__((weak)) unsigned int gs_dns_addr_on(int n) { (void)n; return 0; }
__attribute__((weak)) int gs_sock_open_on(int n, int stream) { (void)n; (void)stream; return -5; }
__attribute__((weak)) unsigned int gs_net_local_ip_on(int n) { (void)n; return 0; }
__attribute__((weak)) int gs_net_default_iap(void) { return 0; }
__attribute__((weak)) int gs_dns_start(const char *n, int l) { (void)n; (void)l; return -5; }
__attribute__((weak)) unsigned int gs_dns_addr(void) { return 0; }
__attribute__((weak)) int gs_sock_open(int s) { (void)s; return -5; }
__attribute__((weak)) int gs_sock_connect(int h, unsigned int ip, int p) { (void)h; (void)ip; (void)p; return -5; }
__attribute__((weak)) int gs_sock_bind(int h, int p) { (void)h; (void)p; return -5; }
__attribute__((weak)) int gs_sock_listen(int h, int b) { (void)h; (void)b; return -5; }
__attribute__((weak)) int gs_sock_accept(int h) { (void)h; return -5; }
__attribute__((weak)) int gs_sock_remote(int h, unsigned int *ip, int *p) { (void)h; (void)ip; (void)p; return -5; }
__attribute__((weak)) int gs_sock_send(int h, const void *b, int l) { (void)h; (void)b; (void)l; return -5; }
__attribute__((weak)) int gs_sock_recv(int h, int m) { (void)h; (void)m; return -5; }
__attribute__((weak)) int gs_sock_take(int h, void *d, int m) { (void)h; (void)d; (void)m; return -5; }
__attribute__((weak)) int gs_sock_close(int h) { (void)h; return -5; }
__attribute__((weak)) unsigned int gs_net_local_ip(void) { return 0; }
__attribute__((weak)) int gs_sock_tls_start(int h, const char *n, int nl, const char *a, int al) { (void)h; (void)n; (void)nl; (void)a; (void)al; return -5; }
__attribute__((weak)) int gs_sock_tls_alpn(int h, char *b, int m) { (void)h; (void)b; (void)m; return -5; }
__attribute__((weak)) int gs_sock_sendto(int h, const void *b, int l, unsigned int ip, int p) { (void)h; (void)b; (void)l; (void)ip; (void)p; return -5; }
__attribute__((weak)) int gs_sock_recvfrom(int h, int m) { (void)h; (void)m; return -5; }
__attribute__((weak)) int gs_sock_from(int h, unsigned int *ip, int *p) { (void)h; (void)ip; (void)p; return -5; }

/* httpglue.cpp (system HTTP, http = "system") */
__attribute__((weak)) int gs_http_start(int n, const char *m, int ml, const char *u, int ul, const char *h, int hl, const void *b, int bl) { (void)n; (void)m; (void)ml; (void)u; (void)ul; (void)h; (void)hl; (void)b; (void)bl; return -5; }
__attribute__((weak)) int gs_http_state(int id) { (void)id; return -5; }
__attribute__((weak)) int gs_http_head(int id, int *s, void *b, int m) { (void)id; (void)b; (void)m; *s = 0; return -5; }
__attribute__((weak)) int gs_http_read(int id, void *b, int m) { (void)id; (void)b; (void)m; return -5; }
__attribute__((weak)) void gs_http_close(int id) { (void)id; }
__attribute__((weak)) void gs_http_reset(int n) { (void)n; }
