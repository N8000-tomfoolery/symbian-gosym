// gosym kernel drivers: the contract between a gosym LDD (runtime/kernel/kglue.cpp) and its user-side clients.
//
// A gosym LDD is a logical device driver whose work is done by a Go program in a kernel thread of its own. The
// logical device and its channels have the name of the driver (gosym.toml "name"). A client loads the driver, opens
// a channel and makes synchronous calls: function number (0 or more), input bytes, output buffer. The Go program
// gets each call as a kernel.Request (go/symbian/kernel) and answers it with a result code and output bytes.
//
// Rules of the contract:
// - Only RBusLogicalChannel::DoControl. DoRequest (asynchronous) and DoCancel return KErrNotSupported.
// - a1 = const TDesC8* input (or NULL), a2 = TDes8* output (or NULL). At most KGoKernMaxIn bytes of input.
// - The result of DoControl is the Go program's result code. Output longer than the client's buffer is cut and the
//   result is KErrOverflow.
// - When the Go program has ended (returned from main, os.Exit, a panic) every call returns KErrDied.
#ifndef GOKERN_H
#define GOKERN_H

const TInt KGoKernMajor = 1;
const TInt KGoKernMinor = 0;
const TInt KGoKernBuild = 0;
const TInt KGoKernMaxIn = 64 * 1024;

#ifndef __KERNEL_MODE__
#include <e32std.h>

// The user-side client. Open() loads the driver first (KErrAlreadyExists is fine).
class RGoKern : public RBusLogicalChannel
	{
public:
	inline TInt Open(const TDesC& aName)
		{
		TInt r = User::LoadLogicalDevice(aName);
		if (r != KErrNone && r != KErrAlreadyExists)
			return r;
		return DoCreate(aName, TVersion(KGoKernMajor, KGoKernMinor, KGoKernBuild), KNullUnit, NULL, NULL, EOwnerThread);
		}
	inline TInt Call(TInt aFunction, const TDesC8& aIn, TDes8& aOut)
		{ return DoControl(aFunction, (TAny*)&aIn, (TAny*)&aOut); }
	};
#endif

#endif
