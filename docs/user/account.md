# Your account

Open the account menu (your avatar in the top right) and choose **My account**. The page has four sections: **Profile**, **Password**, **Security** and **Devices**.

## Profile

- **Avatar**: choose **Change avatar**. Pick your initials, one of the motifs (an open book, a stack of books, reading glasses, a teacup, a cat and more) or upload your own picture. A picture can be PNG, JPEG or WebP up to 5 MB and is cropped to a square. The motifs adapt to the theme.
- **Display name**: how others see you in Tsundoku. Change it and choose **Save**.
- **Username**: the name you sign in with. It is shown for reference.

### Appearance

Under **Appearance** you choose the theme (**Paper** or **Ink**; Ink has three **Colours**: **Black and white**, **Colour dots**, **Woodcut**) and **Light or dark** (**Light**, **Dark**, **System**). It applies to your account on all devices. See [Getting started](getting-started.md#theme-and-colour-mode).

### Shelf

Under **Shelf**, **Books of a series equally tall** shows all volumes of a book series at the same height on the shelves. It is off by default: the spines then differ slightly in height. Manga and comics are always equally tall. It applies to your account on all devices.

### Language

The **Language** card sets the language of the app: **Automatic (browser)**, **English** or **Deutsch**.

## Password

1. Open the **Password** section.
2. Enter your **Current password**, your **New password** and repeat it under **Repeat password**.
3. Choose **Change password**.

Your admin sets a minimum length. The form shows it, and suggests a passphrase of a few words, which is easy to remember. After changing it you stay signed in on this device only: all other devices are signed out.

If you sign in through single sign-on, your account may have no password. You can set one with **Set password**, for example for the day the sign-on provider is down.

## Security

The **Security** section makes your account harder to break into. Once you have a passkey or an authenticator app, a password alone is no longer enough to sign in: Tsundoku asks for a second step. Adding or removing a method asks for your current password.

### Passkeys

A passkey lets you sign in with your fingerprint, face or device PIN, without typing a password. Passkeys cannot be phished.

1. In **Security**, under **Passkeys**, choose **Add passkey**.
2. Give it a **Name** to tell your passkeys apart, for example "iPhone" or "YubiKey".
3. Choose **Create passkey** and confirm with your device.

Each passkey shows when it was added and last used. Remove one with its remove button. Passkeys need a secure connection (HTTPS) and a browser that supports them; otherwise the page says so. A passkey created on one server address does not work on another.

On the sign-in page, use **Sign in with a passkey**. It also works as the second step after a password.

### Authenticator app

An app such as Aegis, 2FAS, Google Authenticator or your password manager creates 6-digit codes.

1. Under **Authenticator app**, choose **Set up**.
2. Scan the QR code with your app, or enter the key by hand.
3. Enter the code the app shows and choose **Activate**.

From now on, signing in with a password asks for a code. To stop, choose **Turn off**.

### Recovery codes

If you lose your passkeys and your authenticator app, a recovery code gets you in. You receive 10 codes when you turn on your first second step.

- Each code works **once**. They are shown only at that moment, so choose **I saved them** only after you stored them somewhere safe, for example in your password manager.
- The page shows how many unused codes are left.
- **Generate new** (**Create codes**) makes a new set. The old codes stop working.

At the sign-in step "Confirm it's you", choose **Use a recovery code** and type one in.

### Linked accounts

If your admin set up single sign-on, you can link your account with **Link … account** and then sign in with that provider. You will be sent to the provider to sign in there. **Unlink** removes the link.

## Devices

### Signed-in devices

The list shows every device you are signed in on, with the last activity. Yours is marked **This device**.

- **Sign out** ends the session of one device.
- **Sign out all other devices** ends all other sessions at once.
- If you do not recognise a device, sign it out and change your password.

### Reader apps and e-readers

Here you create a separate password for each Kobo or reading app, and revoke it when the device is lost. See [E-readers and reading apps](e-readers.md).

## Next

Continue with [E-readers and reading apps](e-readers.md). For how sign-in works behind the scenes, see [Authentication](../authentication.md).
