// goblk.fxt: gosym's primary extension for the file server (README "Block devices"). Mounted as
// RFs::MountFileSystem(fs, "GoBlk", drive) (gosym/symbian/blockdev.Mount), it sits between a Symbian file system
// (Nokia's FAT) and the drive's media and serves every read and write from the block device of a Go program
// (blockdev.Serve) through the IPC server "goblk.<letter>" (goblkproto.h). Built by `gosym bridge goblk`.
//
// It runs inside efile.exe: no big buffers, every error mapped to a code, nothing that can panic. Calls that the file
// server can make from its main thread (Initialise, Dismounted, Caps) never wait for something that needs the file
// server: the Go side answers Connect and Caps without file server calls, and Dismounted calls nothing (a
// synchronous call there deadlocked the file server, qembian 2026-12-18). The factory refuses RemoveExtension while
// a drive object lives (a dismounted mount calls its drive object later; after an unload that faulted the file
// server). Writes come from the client's thread (aMessageHandle): the extension finds the message argument with
// the client's descriptor and uses RMessagePtr2::Read/Write. Verified with Nokia's FAT (ELocal.fsy) of a Nokia 5800
// ROM (Symbian 9.4) in qembian.
#include <f32fsys.h>
#include <d32locd.h>
#include <e32debug.h>
#include "goblkproto.h"

namespace
    {
    _LIT(KExtName, "GoBlk");
    // Answer ELocalBufferSupport: the file server may read into its own buffers (cache) and copy to the client.
    const TBool KLocalBuffers = ETrue;
    const TInt KMaxChunk = 0x10000;      // one IPC transfer
    const TInt KClientChunk = 0x4000;    // the buffer for transfers from and to a client thread (one per drive)

    // The message behind a client-thread transfer: aMessageHandle is the client's request (d32locd.h). Its
    // descriptor arguments are reached with RMessagePtr2::Read/Write and a parameter index.
    class TMsgPtr : public RMessagePtr2
        {
    public:
        explicit TMsgPtr(TInt aHandle) { iHandle = aHandle; }
        };

    // the index of the message argument that holds aPtr (the client's descriptor), or -1
    TInt ParamOf(const RMessage2& aMsg, const TAny* aPtr)
        {
        if (aMsg.Ptr0() == aPtr) return 0;
        if (aMsg.Ptr1() == aPtr) return 1;
        if (aMsg.Ptr2() == aPtr) return 2;
        if (aMsg.Ptr3() == aPtr) return 3;
        return -1;
        }
    }

class RGoBlk : public RSessionBase
    {
public:
    TInt Connect(TInt aDrive)
        {
        TBuf<16> name(KGoBlkServerPrefix);
        name.Append(TChar('A' + aDrive));
        TInt err = CreateSession(name, TVersion(KGoBlkMajor, 0, 0), 2);
        if (err == KErrNone)
            {
            err = ShareAuto();           // the drive thread and the main thread both call
            }
        return err;
        }
    TInt Caps(TGoBlkCaps& aCaps)
        {
        TPckg<TGoBlkCaps> p(aCaps);
        return SendReceive(EGoBlkCaps, TIpcArgs(&p));
        }
    TInt Read(TInt64 aPos, TDes8& aTrg)
        {
        return SendReceive(EGoBlkRead, TIpcArgs(I64LOW(aPos), I64HIGH(aPos), aTrg.MaxLength(), &aTrg));
        }
    TInt Write(TInt64 aPos, const TDesC8& aSrc)
        {
        return SendReceive(EGoBlkWrite, TIpcArgs(I64LOW(aPos), I64HIGH(aPos), &aSrc));
        }
    };

class CGoBlkDrive : public CBaseExtProxyDrive
    {
public:
    // aLive: the factory's count of live drive objects (see CGoBlkFactory::Remove)
    CGoBlkDrive(CProxyDrive* aProxy, CMountCB* aMount, TInt& aLive) : CBaseExtProxyDrive(aProxy, aMount), iLive(aLive),
        iDrive(aMount->Drive().DriveNumber())
        {
        User::LockedInc(iLive);
        }
    ~CGoBlkDrive()
        {
        User::LockedDec(iLive);
        delete iClientBuf;
        RDebug::Print(_L("GOBLK: closed: reads local %d / client %d, writes local %d / client %d, caps %d"),
            iReadLocal, iReadClient, iWriteLocal, iWriteClient, iCaps);
        iBlk.Close();
        }

    TInt Initialise()
        {
        TInt err = iBlk.Connect(iDrive);
        if (err == KErrNone)
            {
            err = iBlk.Caps(iDevCaps);
            }
        RDebug::Print(_L("GOBLK: %c: initialise %d, size %Ld, sector %u"), 'A' + iDrive, err, iDevCaps.iSize,
            iDevCaps.iSectorSize);
        return err;
        }
    // No call to the daemon here. The file server may call this (like Initialise and Caps) from its main thread;
    // a synchronous IPC to the daemon, whose answer needs the file server (an fsync of its image), deadlocked the
    // file server (qembian, 2026-12-18). The daemon syncs when it stops, after the last session has closed.
    TInt Dismounted()
        {
        RDebug::Print(_L("GOBLK: dismounted"));
        return KErrNone;
        }

    // -- reads --
    TInt Read(TInt64 aPos, TInt aLength, TDes8& aTrg)
        {
        iReadLocal++;
        if (aLength > aTrg.MaxLength())
            {
            return KErrArgument;
            }
        aTrg.SetLength(0);
        return ReadInto(aPos, aLength, (TUint8*)aTrg.Ptr(), &aTrg);
        }
    TInt Read(TInt64 aPos, TInt aLength, const TAny* aTrg, TInt aThreadHandle, TInt aOffset, TInt /*aFlags*/)
        {
        return Read(aPos, aLength, aTrg, aThreadHandle, aOffset);
        }
    TInt Read(TInt64 aPos, TInt aLength, const TAny* aTrg, TInt aThreadHandle, TInt aOffset)
        {
        if (aThreadHandle != KLocalMessageHandle)
            {
            iReadClient++;
            return ClientRead(aPos, aLength, aTrg, aThreadHandle, aOffset);
            }
        iReadLocal++;
        TDes8& d = *(TDes8*)aTrg;
        if (aOffset < 0 || aOffset + aLength > d.MaxLength())
            {
            return KErrArgument;
            }
        if (d.Length() < aOffset)
            {
            d.SetLength(aOffset);
            }
        TInt err = ReadInto(aPos, aLength, (TUint8*)d.Ptr() + aOffset, NULL);
        if (err == KErrNone && d.Length() < aOffset + aLength)
            {
            d.SetLength(aOffset + aLength);
            }
        return err;
        }

    // -- writes --
    TInt Write(TInt64 aPos, const TDesC8& aSrc)
        {
        iWriteLocal++;
        return WriteFrom(aPos, aSrc.Ptr(), aSrc.Length());
        }
    TInt Write(TInt64 aPos, TInt aLength, const TAny* aSrc, TInt aThreadHandle, TInt aOffset, TInt /*aFlags*/)
        {
        return Write(aPos, aLength, aSrc, aThreadHandle, aOffset);
        }
    TInt Write(TInt64 aPos, TInt aLength, const TAny* aSrc, TInt aThreadHandle, TInt aOffset)
        {
        if (aThreadHandle != KLocalMessageHandle)
            {
            iWriteClient++;
            return ClientWrite(aPos, aLength, aSrc, aThreadHandle, aOffset);
            }
        iWriteLocal++;
        const TDesC8& s = *(const TDesC8*)aSrc;
        if (aOffset < 0 || aOffset + aLength > s.Length())
            {
            return KErrArgument;
            }
        return WriteFrom(aPos, s.Ptr() + aOffset, aLength);
        }

    // -- the drive's description: the block device, not the card slot --
    TInt Caps(TDes8& anInfo)
        {
        iCaps++;
        TInt base = CBaseExtProxyDrive::Caps(anInfo);   // the slot's own fields (the V3/V4 parts) when it answers
        if (anInfo.MaxLength() < (TInt)sizeof(TLocalDriveCapsV2))
            {
            return KErrArgument;
            }
        if (base != KErrNone || anInfo.Length() < (TInt)sizeof(TLocalDriveCapsV2))
            {
            anInfo.FillZ(Max(anInfo.Length(), (TInt)sizeof(TLocalDriveCapsV2)));
            }
        TLocalDriveCapsV2& c = *(TLocalDriveCapsV2*)anInfo.Ptr();
        c.iSize = iDevCaps.iSize;
        c.iType = EMediaHardDisk;
        c.iBattery = EBatNotSupported;
        c.iDriveAtt = KDriveAttLocal | KDriveAttRemovable;
        c.iMediaAtt = (iDevCaps.iFlags & KGoBlkReadOnly) ? KMediaAttWriteProtected : KMediaAttFormattable;
        c.iFileSystemId = KDriveFileSysFAT;
        c.iHiddenSectors = 0;
        c.iEraseBlockSize = 0;
        if (iCaps <= 3)
            {
            RDebug::Print(_L("GOBLK: caps (slot %d): size %Ld"), base, c.iSize);
            }
        return KErrNone;
        }

    TInt Format(TFormatInfo& /*anInfo*/) { return KErrNotSupported; }
    TInt Format(TInt64 /*aPos*/, TInt /*aLength*/) { return KErrNotSupported; }
    TInt Enlarge(TInt /*aLength*/) { return KErrNotSupported; }
    TInt ReduceSize(TInt /*aPos*/, TInt /*aLength*/) { return KErrNotSupported; }
    TInt DeleteNotify(TInt64 /*aPos*/, TInt /*aLength*/) { return KErrNone; }

    TInt GetInterface(TInt aInterfaceId, TAny*& aInterface, TAny* aInput)
        {
        if (aInterfaceId == CProxyDrive::ELocalBufferSupport)
            {
            return KLocalBuffers ? KErrNone : KErrNotSupported;
            }
        return CBaseExtProxyDrive::GetInterface(aInterfaceId, aInterface, aInput);
        }

private:
    // A transfer between the device and a client thread's descriptor (aDes in the client, at aOffset), through the
    // message's argument and iClientBuf.
    TInt ClientArg(TInt aHandle, const TAny* aDes, TMsgPtr& aMsg, TInt& aParam)
        {
        if (!iClientBuf)
            {
            iClientBuf = HBufC8::New(KClientChunk);
            if (!iClientBuf)
                {
                return KErrNoMemory;
                }
            }
        aMsg = TMsgPtr(aHandle);
        RMessage2 m(aMsg);
        aParam = ParamOf(m, aDes);
        if (aParam < 0)
            {
            RDebug::Print(_L("GOBLK: client transfer: descriptor %08x is no argument of the message"), aDes);
            return KErrNotSupported;
            }
        return KErrNone;
        }
    TInt ClientRead(TInt64 aPos, TInt aLength, const TAny* aTrg, TInt aHandle, TInt aOffset)
        {
        TMsgPtr msg(0);
        TInt param;
        TInt err = ClientArg(aHandle, aTrg, msg, param);
        TPtr8 buf = iClientBuf ? iClientBuf->Des() : TPtr8(NULL, 0);
        for (TInt done = 0; err == KErrNone && done < aLength; )
            {
            TInt n = Min(aLength - done, KClientChunk);
            buf.SetLength(0);
            err = ReadInto(aPos + done, n, (TUint8*)buf.Ptr(), &buf);
            if (err == KErrNone)
                {
                err = msg.Write(param, buf, aOffset + done);
                }
            done += n;
            }
        return err;
        }
    TInt ClientWrite(TInt64 aPos, TInt aLength, const TAny* aSrc, TInt aHandle, TInt aOffset)
        {
        TMsgPtr msg(0);
        TInt param;
        TInt err = ClientArg(aHandle, aSrc, msg, param);
        TPtr8 buf = iClientBuf ? iClientBuf->Des() : TPtr8(NULL, 0);
        for (TInt done = 0; err == KErrNone && done < aLength; )
            {
            TInt n = Min(aLength - done, KClientChunk);
            buf.SetLength(0);
            TPtr8 part((TUint8*)buf.Ptr(), 0, n);
            err = msg.Read(param, part, aOffset + done);
            if (err == KErrNone && part.Length() != n)
                {
                err = KErrArgument;   // the client's descriptor is shorter than the transfer
                }
            if (err == KErrNone)
                {
                err = WriteFrom(aPos + done, part.Ptr(), n);
                }
            done += n;
            }
        return err;
        }

    // read aLength bytes at aPos into aPtr in chunks; aDes (when given) grows with the data
    TInt ReadInto(TInt64 aPos, TInt aLength, TUint8* aPtr, TDes8* aDes)
        {
        while (aLength > 0)
            {
            TInt n = Min(aLength, KMaxChunk);
            TPtr8 p(aPtr, 0, n);
            TInt r = iBlk.Read(aPos, p);
            if (r < 0)
                {
                return r;
                }
            if (p.Length() != n)
                {
                return KErrCorrupt;    // a short read: past the end of the device
                }
            if (aDes)
                {
                aDes->SetLength(aDes->Length() + n);
                }
            aPtr += n;
            aPos += n;
            aLength -= n;
            }
        return KErrNone;
        }
    TInt WriteFrom(TInt64 aPos, const TUint8* aPtr, TInt aLength)
        {
        while (aLength > 0)
            {
            TInt n = Min(aLength, KMaxChunk);
            TInt r = iBlk.Write(aPos, TPtrC8(aPtr, n));
            if (r < 0)
                {
                return r;
                }
            aPtr += n;
            aPos += n;
            aLength -= n;
            }
        return KErrNone;
        }

    TInt& iLive;
    TInt iDrive;
    RGoBlk iBlk;
    TGoBlkCaps iDevCaps;
    HBufC8* iClientBuf;      // CBase zero-fills: NULL until the first client transfer
    TInt iReadLocal, iReadClient, iWriteLocal, iWriteClient, iCaps;
    };

class CGoBlkFactory : public CProxyDriveFactory
    {
private:
    TInt iLive;   // drive objects alive (CBase zero-fills)
public:
    TInt Install() { return SetName(&KExtName); }
    // Refuse RemoveExtension (unloading this code) while a drive object lives: a dismounted mount keeps its drive
    // object and calls it later. After an unload that ran unloaded code and faulted the file server (qembian,
    // 2026-12-18),.
    TInt Remove()
        {
        if (iLive > 0)
            {
            RDebug::Print(_L("GOBLK: remove refused: %d drive objects alive (the extension stays loaded)"), iLive);
            return KErrInUse;
            }
        return CProxyDriveFactory::Remove();
        }
    CProxyDrive* NewProxyDriveL(CProxyDrive* aProxy, CMountCB* aMount)
        {
        RDebug::Print(_L("GOBLK: new proxy drive"));
        return new (ELeave) CGoBlkDrive(aProxy, aMount, iLive);
        }
    };

extern "C" EXPORT_C CProxyDriveFactory* CreateFileSystem()
    {
    return new CGoBlkFactory();
    }
