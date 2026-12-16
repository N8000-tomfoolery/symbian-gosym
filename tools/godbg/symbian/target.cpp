// godbg: the debugged program as a process (create without running, resume, kill, memory layout).
#include <e32std.h>

static RProcess gProc;
static RThread gThread;

// Creates the process without running it; its handle and its main thread's handle for the driver (kernel handle
// arguments: handles of this thread's process).
extern "C" int gd_create(const char* aPath, int aPathLen, const char* aArgs, int aArgsLen, int* aProcess, int* aThread)
	{
	TBuf<256> path, args;
	if (aPathLen > 256 || aArgsLen > 256)
		return KErrTooBig;
	path.Copy(TPtrC8((const TUint8*)aPath, aPathLen));
	args.Copy(TPtrC8((const TUint8*)aArgs, aArgsLen));
	TInt r = gProc.Create(path, args);
	if (r != KErrNone)
		return r;
	TFullName name = gProc.FullName();
	name.Append(_L("::*"));
	TFindThread find(name);
	TFullName tn;
	r = find.Next(tn);
	if (r == KErrNone)
		r = gThread.Open(find);
	if (r != KErrNone)
		{
		gProc.Kill(0);
		gProc.Close();
		return r;
		}
	*aProcess = gProc.Handle();
	*aThread = gThread.Handle();
	return KErrNone;
	}

extern "C" void gd_resume(void) { gProc.Resume(); }
extern "C" void gd_kill(void) { gProc.Kill(0); }
extern "C" int gd_pid(void) { return (TInt)gProc.Id(); }

// 0 while it runs, else 1 and the exit type (0 kill, 1 terminate, 2 panic) and reason.
extern "C" int gd_exited(int* aType, int* aReason)
	{
	if (gProc.ExitType() == EExitPending)
		return 0;
	*aType = gProc.ExitType();
	*aReason = gProc.ExitReason();
	return 1;
	}

extern "C" int gd_meminfo(unsigned* aCode, unsigned* aCodeSize, unsigned* aData)
	{
	TModuleMemoryInfo mi;
	TInt r = gProc.GetMemoryInfo(mi);
	if (r != KErrNone)
		return r;
	*aCode = mi.iCodeBase;
	*aCodeSize = mi.iCodeSize + mi.iConstDataSize;
	*aData = mi.iInitialisedDataBase;
	return KErrNone;
	}
