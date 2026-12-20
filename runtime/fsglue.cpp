// The file server's file system administration (RFs, f32file.h) for gosym/symbian/fileserver: load and unload a
// file system plugin (.fsy), mount it on a drive, dismount, the safe-removal notice, and the drive's state. Each call
// opens its own RFs session: loaded file systems and mounts belong to the file server, not to a session.
//
// Names cross as UTF-8. Results >= 0 are values (lengths), < 0 Symbian error codes. Every call runs on a worker
// thread (gs_fs_start): the file server may call back into this program meanwhile (a drive it serves).
#include <e32base.h>
#include <f32file.h>
#include <babackup.h>
#include <utf.h>

namespace {

void FromUtf8(TDes& aOut, const char* aIn, int aLen)
    {
    TPtrC8 in((const TUint8*)aIn, aLen);
    if (CnvUtfConverter::ConvertToUnicodeFromUtf8(aOut, in) != KErrNone)
        aOut.Copy(in.Left(aOut.MaxLength()));
    }

int ToUtf8(char* aOut, int aMax, const TDesC& aIn)
    {
    TPtr8 out((TUint8*)aOut, aMax);
    if (CnvUtfConverter::ConvertFromUnicodeToUtf8(out, aIn) < 0)
        out.Copy(aIn.Left(aMax));
    return out.Length();
    }

}  // namespace

namespace {

// RFs::AddFileSystem(aFileName): load a .fsy (searched in \sys\bin). KErrAlreadyExists when it is loaded already.
static int DoAdd(const char* aName, int aLen)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFileName name;
    FromUtf8(name, aName, aLen);
    err = fs.AddFileSystem(name);
    fs.Close();
    return err;
    }

// RFs::RemoveFileSystem(aFileSystemName). KErrInUse while it is mounted or its objects live.
static int DoRemove(const char* aName, int aLen)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name;
    FromUtf8(name, aName, aLen);
    err = fs.RemoveFileSystem(name);
    fs.Close();
    return err;
    }

// RFs::MountFileSystem(aFileSystemName, aDrive, aIsSync): aIsSync EFalse gives the drive its own file server thread.
static int DoMount(const char* aName, int aLen, int aDrive, int aSync)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name;
    FromUtf8(name, aName, aLen);
    err = fs.MountFileSystem(name, aDrive, aSync ? ETrue : EFalse);
    fs.Close();
    return err;
    }

// RFs::AddExtension(aFileName) (a .fxt), RemoveExtension(aExtensionName), MountExtension(aExtensionName, aDrive),
// DismountExtension(aExtensionName, aDrive): aOp 0..3.
static int DoExt(int aOp, const char* aName, int aLen, int aDrive)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name;
    FromUtf8(name, aName, aLen);
    switch (aOp)
        {
        case 0: err = fs.AddExtension(name); break;
        case 1: err = fs.RemoveExtension(name); break;
        case 2: err = fs.MountExtension(name, aDrive); break;
        case 3: err = fs.DismountExtension(name, aDrive); break;
        default: err = KErrArgument;
        }
    fs.Close();
    return err;
    }

// RFs::MountFileSystem(aFileSystemName, aExtensionName, aDrive, aIsSync): the file system with a primary extension
// between it and the media.
static int DoMountExt(const char* aName, int aLen, const char* aExt, int aExtLen, int aDrive, int aSync)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name, ext;
    FromUtf8(name, aName, aLen);
    FromUtf8(ext, aExt, aExtLen);
    err = fs.MountFileSystem(name, ext, aDrive, aSync ? ETrue : EFalse);
    fs.Close();
    return err;
    }

// RFs::FinaliseDrive(aDrive, aMode) (TFinaliseDrvMode), or RFs::FinaliseDrives() for aDrive < 0. FinaliseDrive is
// 9.4 API (the 9.3 SDK that gosym builds against lacks it): looked up in efsrv.dll by its 9.4 ordinal, 352 (S60 5th
// Edition SDK efsrv.dso); KErrNotSupported where the export is missing. Under the ARM EABI a member function takes
// `this` first, so the export is called as a plain function.
static int DoFinalise(int aDrive, int aMode)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    if (aDrive < 0)
        {
        err = fs.FinaliseDrives();
        }
    else
        {
        typedef TInt (*TFinaliseDrive)(const RFs*, TInt, TInt);
        const TInt KOrdFinaliseDrive = 352;
        RLibrary lib;
        err = lib.Load(_L("efsrv.dll"));
        if (err == KErrNone)
            {
            TFinaliseDrive f = (TFinaliseDrive)lib.Lookup(KOrdFinaliseDrive);
            err = f ? f(&fs, aDrive, aMode) : KErrNotSupported;
            lib.Close();
            }
        }
    fs.Close();
    return err;
    }

// RFs::DismountFileSystem(aFileSystemName, aDrive). KErrInUse while files are open on the drive.
static int DoDismount(const char* aName, int aLen, int aDrive)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name;
    FromUtf8(name, aName, aLen);
    err = fs.DismountFileSystem(name, aDrive);
    fs.Close();
    return err;
    }

// RFs::NotifyDismount(aDrive, aStat, aMode) and its completion, at most aTimeoutMs (0: no limit); on the limit
// RFs::NotifyDismountCancel and KErrTimedOut.
static int DoNotifyDismount(int aDrive, int aMode, int aTimeoutMs)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TRequestStatus st;
    fs.NotifyDismount(aDrive, st, (TNotifyDismountMode)aMode);
    if (aTimeoutMs > 0)
        {
        RTimer timer;
        err = timer.CreateLocal();
        if (err == KErrNone)
            {
            TRequestStatus tst;
            timer.After(tst, aTimeoutMs * 1000);
            User::WaitForRequest(st, tst);
            if (st == KRequestPending)
                {
                fs.NotifyDismountCancel(st);
                User::WaitForRequest(st);
                timer.Close();
                fs.Close();
                return KErrTimedOut;
                }
            timer.Cancel();
            User::WaitForRequest(tst);
            timer.Close();
            }
        else
            User::WaitForRequest(st);
        }
    else
        User::WaitForRequest(st);
    err = st.Int();
    fs.Close();
    return err;
    }

// RFs::FileSystemName(aName, aDrive): the length of the UTF-8 name in aOut, or an error (KErrNotFound: nothing
// mounted).
static int DoName(int aDrive, char* aOut, int aMax)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name;
    err = fs.FileSystemName(name, aDrive);
    fs.Close();
    return err != KErrNone ? err : ToUtf8(aOut, aMax, name);
    }

// RFs::ExtensionName(aName, aDrive, aPos): the UTF-8 name of the extension at position aPos (0: the primary) on
// aDrive, its length as the result, or an error (KErrNotFound: none there).
static int DoExtName(int aDrive, int aPos, char* aOut, int aMax)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TFullName name;
    err = fs.ExtensionName(name, aDrive, aPos);
    fs.Close();
    return err != KErrNone ? err : ToUtf8(aOut, aMax, name);
    }

// TOpenFileScan: the files open in the file server, one UTF-8 line per file, "<thread full name>\t<path>\n". The
// path has no drive letter (the file server gives none: CFileCB::FileName). Its length as the result; the list is
// cut at aMax.
static int DoOpenFiles(char* aOut, int aMax)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TOpenFileScan scan(fs);
    TPtr8 out((TUint8*)aOut, aMax);
    TFileName line;
    FOREVER
        {
        CFileList* list = NULL;
        TRAP(err, scan.NextL(list));
        if (err != KErrNone || !list)
            break;
        TFullName thread(_L("?"));
        RThread t;
        if (t.Open(scan.ThreadId()) == KErrNone)
            {
            thread = t.FullName();
            t.Close();
            }
        for (TInt i = 0; i < list->Count(); i++)
            {
            line = (*list)[i].iName;
            TBuf8<KMaxFullName * 2 + 2> l8;
            TPtr8 p((TUint8*)l8.Ptr(), l8.MaxLength());
            p.SetLength(ToUtf8((char*)l8.Ptr(), l8.MaxLength() - 2, thread));
            p.Append('\t');
            TInt n = ToUtf8((char*)p.Ptr() + p.Length(), p.MaxLength() - p.Length() - 1, line);
            p.SetLength(p.Length() + n);
            p.Append('\n');
            if (out.Length() + p.Length() > out.MaxLength())
                break;
            out.Append(p);
            }
        delete list;
        }
    fs.Close();
    return err != KErrNone ? err : out.Length();
    }

// RFs::Drive(aDriveInfo, aDrive): aOut = TDriveInfo iType, iDriveAtt, iMediaAtt.
static int DoDrive(int aDrive, int* aOut)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TDriveInfo di;
    err = fs.Drive(di, aDrive);
    fs.Close();
    if (err == KErrNone)
        {
        aOut[0] = di.iType;
        aOut[1] = (int)di.iDriveAtt;
        aOut[2] = (int)di.iMediaAtt;
        }
    return err;
    }

// RFs::Volume(aVolInfo, aDrive): aSizes = iSize, iFree; aUid = iUniqueID; the UTF-8 volume name in aName (its length
// is the result).
static int DoVolume(int aDrive, long long* aSizes, unsigned* aUid, char* aName, int aMax)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    TVolumeInfo vi;
    err = fs.Volume(vi, aDrive);
    fs.Close();
    if (err != KErrNone)
        return err;
    aSizes[0] = vi.iSize;
    aSizes[1] = vi.iFree;
    *aUid = vi.iUniqueID;
    return ToUtf8(aName, aMax, vi.iName);
    }

// RFs::RemountDrive(aDrive, NULL, aFlags): the file server remounts the drive; with flag 1
// (KMediaRemountForceMediaChange in later f32file.h) the local media subsystem forces a media change on the socket,
// as a card removal and insert do. On the 5800 it returns KErrNotReady (-18) while the card restarts.
static int DoRemount(int aDrive, int aFlags)
    {
    RFs fs;
    TInt err = fs.Connect();
    if (err != KErrNone)
        return err;
    err = fs.RemountDrive(aDrive, NULL, (TUint)aFlags);
    fs.Close();
    return err;
    }

}  // namespace

// ---- every call runs on a worker thread (GsRunOffThread, symrt.cpp): the Go thread keeps serving meanwhile ----
TInt GsRunOffThread(TInt (*aFn)(TAny*), TAny* aArg);

namespace {
enum TFsOp { EAdd, ERemove, EMount, EExt, EMountExt, EFinalise, EDismount, ENotifyDismount, EName, EDrive, EVolume, EExtName, EOpenFiles, ERemount };
struct TFsJob {
    TInt iOp;
    TBuf8<256> iName, iExt;
    TInt iDrive, iA, iB;
    char* iOut; TInt iOutMax;        // Go memory, alive until the request completes
    long long* iSizes; unsigned* iUid; int* iInts;
};
TInt FsJobRun(TAny* aJob)
    {
    TFsJob* j = (TFsJob*)aJob;
    const char* n = (const char*)j->iName.Ptr(); TInt nl = j->iName.Length();
    TInt r;
    switch (j->iOp)
        {
        case EAdd: r = DoAdd(n, nl); break;
        case ERemove: r = DoRemove(n, nl); break;
        case EMount: r = DoMount(n, nl, j->iDrive, j->iA); break;
        case EExt: r = DoExt(j->iA, n, nl, j->iDrive); break;
        case EMountExt: r = DoMountExt(n, nl, (const char*)j->iExt.Ptr(), j->iExt.Length(), j->iDrive, j->iA); break;
        case EFinalise: r = DoFinalise(j->iDrive, j->iA); break;
        case EDismount: r = DoDismount(n, nl, j->iDrive); break;
        case ENotifyDismount: r = DoNotifyDismount(j->iDrive, j->iA, j->iB); break;
        case EName: r = DoName(j->iDrive, j->iOut, j->iOutMax); break;
        case EDrive: r = DoDrive(j->iDrive, j->iInts); break;
        case EVolume: r = DoVolume(j->iDrive, j->iSizes, j->iUid, j->iOut, j->iOutMax); break;
        case EExtName: r = DoExtName(j->iDrive, j->iA, j->iOut, j->iOutMax); break;
        case EOpenFiles: r = DoOpenFiles(j->iOut, j->iOutMax); break;
        case ERemount: r = DoRemount(j->iDrive, j->iA); break;
        default: r = KErrArgument;
        }
    delete j;
    return r;
    }
}  // namespace

extern "C" {
// Start file server call aOp (TFsOp) on a worker thread: a request id for gs_req_poll / Await, or an error. The
// output pointers (Go memory) must stay valid until the request completes.
int gs_fs_start(int aOp, const char* aName, int aLen, const char* aExt, int aExtLen, int aDrive, int aA, int aB,
                char* aOut, int aOutMax, long long* aSizes, unsigned* aUid, int* aInts)
    {
    TFsJob* j = new TFsJob;
    if (!j)
        return KErrNoMemory;
    j->iOp = aOp;
    j->iName.Copy(TPtrC8((const TUint8*)aName, Min(aLen, 256)));
    j->iExt.Copy(TPtrC8((const TUint8*)aExt, Min(aExtLen, 256)));
    j->iDrive = aDrive; j->iA = aA; j->iB = aB;
    j->iOut = aOut; j->iOutMax = aOutMax; j->iSizes = aSizes; j->iUid = aUid; j->iInts = aInts;
    TInt id = GsRunOffThread(FsJobRun, j);
    if (id < 0)
        delete j;
    return id;
    }
}  // extern "C"

// ---- backup operations (bafl CBaBackupSessionWrapper): Symbian's "close your files" signal ----
// Observers (MBackupOperationObserver) close their files at EStart and open them again at EEnd/EAbort: the thumbnail
// server closes its stores on removable drives, File manager uses it before a format. Synchronous calls to the backup
// server, from the calling thread. The server remembers the session that started the operation: when that session
// closes (also when the process dies) it ends the operation for the observers.

extern "C" void* gs_backup_start(int aFileFlag, int* aErr)
    {
    // The server checks WriteDeviceData (ClientMessageSchema) but RBaBackupSession drops the error: check it here.
    if (!RProcess().HasCapability(ECapabilityWriteDeviceData))
        {
        *aErr = KErrPermissionDenied;
        return NULL;
        }
    CBaBackupSessionWrapper* w = NULL;
    TRAPD(err, w = CBaBackupSessionWrapper::NewL());
    if (err == KErrNone && w->IsBackupOperationRunning())
        err = KErrServerBusy;           // a real backup or another client's operation
    if (err == KErrNone)
        {
        TBackupOperationAttributes a((MBackupObserver::TFileLockFlags)aFileFlag, MBackupOperationObserver::EStart);
        TRAP(err, w->NotifyBackupOperationL(a));
        if (err == KErrNone && !w->IsBackupOperationRunning())
            err = KErrServerBusy;       // the server refused (another client is busy)
        }
    if (err != KErrNone)
        {
        delete w;
        w = NULL;
        }
    *aErr = err;
    return w;
    }

extern "C" int gs_backup_end(void* aOp, int aFileFlag, int aAbort)
    {
    CBaBackupSessionWrapper* w = (CBaBackupSessionWrapper*)aOp;
    TBackupOperationAttributes a((MBackupObserver::TFileLockFlags)aFileFlag,
        aAbort ? MBackupOperationObserver::EAbort : MBackupOperationObserver::EEnd);
    TRAPD(err, w->NotifyBackupOperationL(a));
    delete w;
    return err;
    }

extern "C" int gs_backup_running()
    {
    CBaBackupSessionWrapper* w = NULL;
    TRAPD(err, w = CBaBackupSessionWrapper::NewL());
    if (err != KErrNone)
        return err;
    TInt r = w->IsBackupOperationRunning() ? 1 : 0;
    delete w;
    return r;
    }
