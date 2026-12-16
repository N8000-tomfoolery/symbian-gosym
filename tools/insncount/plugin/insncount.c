/*
 * insncount: a QEMU TCG plugin that counts executed guest instructions per translated block (gosym
 * tools/insncount). At exit it writes OUT: "total N" (all executed instructions) and one line "ADDR COUNT" per
 * block start address (hex address, decimal instructions executed in blocks that start there).
 *
 *   qemu-system-arm ... -plugin insncount.so,out=FILE
 *
 * Written for the QEMU plugin API version 7 (QEMU 11: callbacks without the plugin id).
 *
 * Counting is a callback per block execution (QEMU_PLUGIN_CB_NO_REGS): simple and exact, a few times slower than
 * running without the plugin. Blocks translated again at the same address add to the same entry.
 */
#include <glib.h>
#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <qemu-plugin.h>

QEMU_PLUGIN_EXPORT int qemu_plugin_version = QEMU_PLUGIN_VERSION;

typedef struct { uint64_t addr; uint64_t count; } Entry;      /* one per block start address */
typedef struct { Entry *e; unsigned n; } Block;                /* one per translation */

static GHashTable *entries;   /* addr -> Entry* */
static GMutex lock;
static uint64_t total;
static char *out_path;

static void exec_cb(unsigned int vcpu, void *udata)
{
    Block *b = udata;
    (void)vcpu;
    b->e->count += b->n;        /* one vCPU (the Syborg board): no atomics needed */
    total += b->n;
}

static void tb_trans(struct qemu_plugin_tb *tb, void *userdata)
{
    uint64_t addr = qemu_plugin_tb_vaddr(tb);
    Block *b = g_new0(Block, 1);
    (void)userdata;
    g_mutex_lock(&lock);
    Entry *e = g_hash_table_lookup(entries, &addr);
    if (!e) {
        e = g_new0(Entry, 1);
        e->addr = addr;
        g_hash_table_insert(entries, &e->addr, e);
    }
    g_mutex_unlock(&lock);
    b->e = e;
    b->n = qemu_plugin_tb_n_insns(tb);
    qemu_plugin_register_vcpu_tb_exec_cb(tb, exec_cb, QEMU_PLUGIN_CB_NO_REGS, b);
}

static void at_exit(void *p)
{
    GHashTableIter it;
    gpointer k, v;
    FILE *f = fopen(out_path, "w");
    (void)p;
    if (!f) {
        qemu_plugin_outs("insncount: cannot write the output file\n");
        return;
    }
    fprintf(f, "total %" PRIu64 "\n", total);
    g_hash_table_iter_init(&it, entries);
    while (g_hash_table_iter_next(&it, &k, &v)) {
        Entry *e = v;
        if (e->count)
            fprintf(f, "%" PRIx64 " %" PRIu64 "\n", e->addr, e->count);
    }
    fclose(f);
}

QEMU_PLUGIN_EXPORT int qemu_plugin_install(qemu_plugin_id_t id, const qemu_info_t *info, int argc, char **argv)
{
    (void)info;
    for (int i = 0; i < argc; i++) {
        if (g_str_has_prefix(argv[i], "out="))
            out_path = g_strdup(argv[i] + 4);
    }
    if (!out_path) {
        fprintf(stderr, "insncount: usage -plugin insncount.so,out=FILE\n");
        return -1;
    }
    entries = g_hash_table_new(g_int64_hash, g_int64_equal);
    qemu_plugin_register_vcpu_tb_trans_cb(id, tb_trans, NULL);
    qemu_plugin_register_atexit_cb(id, at_exit, NULL);
    return 0;
}
