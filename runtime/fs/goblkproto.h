// goblk: the block interface between the file server's primary extension goblk.fxt (goblk.cpp) and a Go program
// that serves a block device with gosym/symbian/blockdev (README "Block devices"). One IPC server per drive, named
// "goblk." plus the drive letter ("goblk.E"); version 1.0.0; sharable sessions (the file server's threads share one).
#ifndef GOBLKPROTO_H
#define GOBLKPROTO_H

#include <e32std.h>

_LIT(KGoBlkServerPrefix, "goblk.");
const TInt KGoBlkMajor = 1;

enum TGoBlkOp
    {
    EGoBlkCaps = 1,   // (out TPckgBuf<TGoBlkCaps>)
    EGoBlkRead,       // (pos low, pos high, length, out des8) -> bytes read
    EGoBlkWrite,      // (pos low, pos high, in des8)
    EGoBlkFlush,      // ()
    EGoBlkShutdown    // () the server stops once the last session has closed
    };

class TGoBlkCaps
    {
public:
    TInt64 iSize;        // bytes
    TUint32 iSectorSize; // bytes (512)
    TUint32 iFlags;      // KGoBlkReadOnly
    };
const TUint32 KGoBlkReadOnly = 1;

#endif
