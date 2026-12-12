//go:build darwin && cgo

package keychain

/*
#cgo LDFLAGS: -framework CoreFoundation -framework Security
#include <stdlib.h>
#include <string.h>
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>

static CFStringRef kc_str(const char *s) {
	return CFStringCreateWithCString(NULL, s, kCFStringEncodingUTF8);
}

// kc_query builds {class: generic password, service, account}. The caller
// releases the result.
static CFMutableDictionaryRef kc_query(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef s = kc_str(service);
	CFStringRef a = kc_str(account);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, s);
	CFDictionarySetValue(q, kSecAttrAccount, a);
	CFRelease(s);
	CFRelease(a);
	return q;
}

static OSStatus kc_get(const char *service, const char *account, void **out, size_t *out_len) {
	CFMutableDictionaryRef q = kc_query(service, account);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef result = NULL;
	OSStatus st = SecItemCopyMatching(q, &result);
	CFRelease(q);
	if (st != errSecSuccess) {
		return st;
	}
	CFDataRef data = (CFDataRef)result;
	CFIndex n = CFDataGetLength(data);
	*out = malloc(n > 0 ? (size_t)n : 1);
	memcpy(*out, CFDataGetBytePtr(data), (size_t)n);
	*out_len = (size_t)n;
	CFRelease(result);
	return errSecSuccess;
}

// kc_set replaces any existing item with a new one. The new item gets the
// default access list. That list trusts only the calling app.
static OSStatus kc_set(const char *service, const char *account, const char *label,
                       const void *data, size_t len) {
	CFMutableDictionaryRef q = kc_query(service, account);
	OSStatus st = SecItemDelete(q);
	if (st != errSecSuccess && st != errSecItemNotFound) {
		CFRelease(q);
		return st;
	}
	CFDataRef d = CFDataCreate(NULL, data, (CFIndex)len);
	CFStringRef l = kc_str(label);
	CFDictionarySetValue(q, kSecValueData, d);
	CFDictionarySetValue(q, kSecAttrLabel, l);
	st = SecItemAdd(q, NULL);
	CFRelease(d);
	CFRelease(l);
	CFRelease(q);
	return st;
}

static OSStatus kc_delete(const char *service, const char *account) {
	CFMutableDictionaryRef q = kc_query(service, account);
	OSStatus st = SecItemDelete(q);
	CFRelease(q);
	return st;
}

static void kc_wipe_free(void *p, size_t n) {
	if (p) {
		memset(p, 0, n);
		free(p);
	}
}

static char *kc_message(OSStatus st) {
	CFStringRef m = SecCopyErrorMessageString(st, NULL);
	if (!m) {
		return NULL;
	}
	CFIndex max = CFStringGetMaximumSizeForEncoding(CFStringGetLength(m), kCFStringEncodingUTF8) + 1;
	char *buf = malloc((size_t)max);
	if (!CFStringGetCString(m, buf, max, kCFStringEncodingUTF8)) {
		free(buf);
		buf = NULL;
	}
	CFRelease(m);
	return buf;
}
*/
import "C"

import (
	"fmt"
	"unicode/utf8"
	"unsafe"
)

// Get returns the secret stored for service/account.
func Get(service, account string) (string, error) {
	if err := validate(service, account); err != nil {
		return "", err
	}
	cs, ca := C.CString(service), C.CString(account)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))

	var out unsafe.Pointer
	var n C.size_t
	if st := C.kc_get(cs, ca, &out, &n); st != C.errSecSuccess {
		return "", statusErr(st)
	}
	defer C.kc_wipe_free(out, n)
	return C.GoStringN((*C.char)(out), C.int(n)), nil
}

// Set stores secret for service/account. It replaces any existing item. The new
// item's access list trusts only the calling binary.
func Set(service, account, label, secret string) error {
	if err := validate(service, account); err != nil {
		return err
	}
	if !utf8.ValidString(label) {
		return fmt.Errorf("keychain: label must be valid UTF-8")
	}
	cs, ca, cl := C.CString(service), C.CString(account), C.CString(label)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(cl))

	data := C.CBytes([]byte(secret))
	defer C.kc_wipe_free(data, C.size_t(len(secret)))

	if st := C.kc_set(cs, ca, cl, data, C.size_t(len(secret))); st != C.errSecSuccess {
		return statusErr(st)
	}
	return nil
}

// Delete removes the item for service/account.
func Delete(service, account string) error {
	if err := validate(service, account); err != nil {
		return err
	}
	cs, ca := C.CString(service), C.CString(account)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	if st := C.kc_delete(cs, ca); st != C.errSecSuccess {
		return statusErr(st)
	}
	return nil
}

func validate(service, account string) error {
	if service == "" || account == "" {
		return fmt.Errorf("keychain: service and account are required")
	}
	if !utf8.ValidString(service) || !utf8.ValidString(account) {
		return fmt.Errorf("keychain: service and account must be valid UTF-8")
	}
	return nil
}

func statusErr(st C.OSStatus) error {
	switch st {
	case C.errSecItemNotFound:
		return ErrNotFound
	case C.errSecUserCanceled, C.errSecAuthFailed:
		return ErrDenied
	case C.errSecInteractionNotAllowed:
		return ErrNoUI
	}
	msg := "unknown error"
	if m := C.kc_message(st); m != nil {
		msg = C.GoString(m)
		C.free(unsafe.Pointer(m))
	}
	return fmt.Errorf("keychain: %s (OSStatus %d)", msg, int32(st))
}
