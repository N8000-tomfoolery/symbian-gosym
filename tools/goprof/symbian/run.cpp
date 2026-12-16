// goprof: start the program to profile and watch it (gp_start, gp_running).
#include <e32std.h>

static RProcess gProc;
static TBool gHave = EFalse;

extern "C" int gp_start(const char* aExe, const char* aArgs)
	{
	TPtrC8 e((const TUint8*)aExe, User::StringLength((const TUint8*)aExe));
	TPtrC8 a((const TUint8*)aArgs, User::StringLength((const TUint8*)aArgs));
	if (e.Length() > KMaxFileName || a.Length() > 256)
		return KErrArgument;
	TBuf<KMaxFileName> exe;
	TBuf<256> args;
	exe.Copy(e);
	args.Copy(a);
	TInt r = gProc.Create(exe, args);
	if (r != KErrNone)
		return r;
	gHave = ETrue;
	gProc.Resume();
	return KErrNone;
	}

extern "C" int gp_running(void)
	{
	return gHave && gProc.ExitType() == EExitPending;
	}
