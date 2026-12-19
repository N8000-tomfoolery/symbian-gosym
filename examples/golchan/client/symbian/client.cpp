// golchanc: the tests of the golchan driver (../../main.go), with the plain Symbian client API: RBusLogicalChannel's
// DoCreate, DoControl, DoRequest and DoCancel. Each test writes one line "name: result" into the caller's buffer.
#include <e32std.h>

class RGoLChan : public RBusLogicalChannel
	{
public:
	TInt Open(const TDesC& aDevice, TInt aUnit, const TDesC8* aInfo, const TVersion& aVer)
		{ return DoCreate(aDevice, aVer, aUnit, NULL, aInfo, EOwnerThread); }
	TInt Control(TInt aFn, TAny* a1 = NULL, TAny* a2 = NULL) { return DoControl(aFn, a1, a2); }
	void Request(TInt aReqNo, TRequestStatus& aStatus, TAny* a1 = NULL, TAny* a2 = NULL)
		{ DoRequest(aReqNo, aStatus, a1, a2); }
	void Cancel(TUint aMask) { DoCancel(aMask); }
	};

_LIT(KDev, "GoLChan");
_LIT(KDev2, "GoLChan.Two");
static const TVersion KVer(2, 1, 0);

static TPtr8* gOut;
static TInt gFails;

static void Line(const char* aName, TInt aGot, TInt aWant, const TDesC8& aExtra = KNullDesC8)
	{
	TBool ok = aGot == aWant;
	if (!ok)
		gFails++;
	TBuf8<200> l;
	l.Format(_L8("%s: %d (want %d) %S %s\n"), aName, aGot, aWant, &aExtra, ok ? "ok" : "FAIL");
	if (gOut->Length() + l.Length() <= gOut->MaxLength())
		gOut->Append(l);
	}

static TInt WaitFor(TRequestStatus& aStatus, TInt aMs)
	{
	RTimer t;
	t.CreateLocal();
	TRequestStatus ts;
	t.After(ts, aMs * 1000);
	User::WaitForRequest(aStatus, ts);
	if (ts == KRequestPending)
		{
		t.Cancel();
		User::WaitForRequest(ts);
		}
	t.Close();
	return aStatus.Int();
	}

// Runs all tests; returns the number of failures.
extern "C" int glc_run(void* aOut, int aMax, int* aLen)
	{
	TPtr8 out((TUint8*)aOut, 0, aMax);
	gOut = &out;
	gFails = 0;
	TInt r = User::LoadLogicalDevice(_L("golchan"));
	Line("load", r == KErrAlreadyExists ? KErrNone : r, KErrNone);

	RGoLChan bad;
	Line("open, version 3.0.0", bad.Open(KDev, 0, NULL, TVersion(3, 0, 0)), KErrNotSupported);
	Line("open, refused unit 1", bad.Open(KDev, 1, NULL, KVer), -21);
	Line("open, unknown device", bad.Open(_L("GoLChan.None"), 0, NULL, KVer), KErrNotFound);

	RGoLChan ch, ch2;
	_LIT8(KInfo, "hello-info");
	r = ch.Open(KDev, 0, &KInfo, KVer);
	Line("open GoLChan unit 0 with info", r, KErrNone);
	if (r != KErrNone)
		{
		*aLen = out.Length();
		return gFails;
		}
	Line("open GoLChan.Two (second device)", ch2.Open(KDev2, 0, NULL, KVer), KErrNone);
	Line("who, device 1", ch2.Control(5), 1000);
	Line("who, device 0 with info", ch.Control(5), 10);
	Line("control inc 41", ch.Control(1, (TAny*)41), 42);

	TBuf8<16> echo;
	_LIT8(KAbc, "abc");
	r = ch.Control(0, (TAny*)&KAbc, &echo);
	Line("control echo (DesRead, DesWrite)", r, KErrNone, echo);
	Line("echo text", echo == _L8("ABC"), ETrue);

	TUint32 pair[2] = { 7, 35 };
	TInt sum = 0;
	Line("control sum (RawRead, RawWrite)", ch.Control(2, pair, &sum), KErrNone);
	Line("sum", sum, 42);
	Line("raw read of a kernel address", ch.Control(3, (TAny*)0xC8000000), KErrBadDescriptor);
	Line("raw read of address 4", ch.Control(3, (TAny*)4), KErrBadDescriptor);

	TBuf8<20> di(_L8("12345"));
	Line("DesLength, DesMaxLength", ch.Control(4, &di), 5 * 65536 + 20);
	TBuf8<8> shortBuf;
	Line("DesWrite, KTruncateToMaxLength", ch.Control(7, NULL, &shortBuf), KErrNone, shortBuf);
	Line("truncated length", shortBuf.Length(), 8);
	Line("DesWrite past the maximum", ch.Control(8, NULL, &shortBuf), KErrOverflow);
	Line("control needs TCB", ch.Control(6), KErrPermissionDenied);
	Line("rename needs WriteDeviceData", ch.Control(10), KErrPermissionDenied);
	Line("unknown control", ch.Control(40), KErrNotSupported);

	TRequestStatus s1, s2;
	TBuf8<32> d1, d2;
	TTime t0;
	t0.UniversalTime();
	ch.Request(0, s1, (TAny*)50, &d1);
	Line("request timer 50 ms", WaitFor(s1, 3000), KErrNone, d1);
	TTime t1;
	t1.UniversalTime();
	Line("timer took >= 50 ms", t1.MicroSecondsFrom(t0).Int64() >= 50000, ETrue);

	ch.Request(0, s1, (TAny*)150, &d1);
	ch2.Request(0, s2, (TAny*)30, &d2);
	Line("two timers: 30 ms (device 1)", WaitFor(s2, 3000), KErrNone, d2);
	Line("two timers: 150 ms still pending then", s1.Int(), KRequestPending);
	Line("two timers: 150 ms", WaitFor(s1, 3000), KErrNone, d1);

	ch.Request(1, s1);
	Line("request wait: pending", s1.Int(), KRequestPending);
	ch.Cancel(1 << 1);
	Line("request wait: cancelled", WaitFor(s1, 3000), KErrCancel);
	ch.Request(2, s1);
	Line("request failed by the driver", WaitFor(s1, 3000), KErrArgument);
	ch.Request(3, s1);
	Line("request needs TCB", WaitFor(s1, 3000), KErrPermissionDenied);
	ch.Request(9, s1);
	Line("unknown request", WaitFor(s1, 3000), KErrNotSupported);

	// Speed: synchronous calls through the Go thread.
	TTime a;
	a.UniversalTime();
	for (TInt i = 0; i < 200; i++)
		ch.Control(1, (TAny*)i);
	TTime b;
	b.UniversalTime();
	TInt us = (TInt)(b.MicroSecondsFrom(a).Int64() / 200);
	TBuf8<40> speed;
	speed.Format(_L8("%d us per DoControl"), us);
	Line("200 controls", KErrNone, KErrNone, speed);

	TBuf8<160> st;
	ch.Control(9, NULL, &st);
	Line("stats", KErrNone, KErrNone, st);

	// A request still pending when its channel closes gets KErrCancel.
	ch2.Request(1, s2);
	ch2.Close();
	Line("request pending at close", WaitFor(s2, 3000), KErrCancel);
	ch.Close();
	*aLen = out.Length();
	return gFails;
	}
