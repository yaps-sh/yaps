// Runs the browser's passkey prompt for forms marked with data-passkey, then
// submits them with the answer.
(function () {
    const toBytes = (text) => Uint8Array.from(
        atob(text.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0),
    );
    const toText = (buffer) => btoa(String.fromCharCode(...new Uint8Array(buffer)))
        .replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

    // The browser has functions for both of these, but older browsers and some
    // password managers don't support them yet.
    function decodeOptions(options) {
        options.challenge = toBytes(options.challenge);
        if (options.user) options.user.id = toBytes(options.user.id);
        for (const list of [options.excludeCredentials, options.allowCredentials]) {
            (list || []).forEach((c) => { c.id = toBytes(c.id); });
        }
        return options;
    }

    function encodeCredential(credential) {
        const { response } = credential;
        const out = {
            id: credential.id,
            rawId: toText(credential.rawId),
            type: credential.type,
            authenticatorAttachment: credential.authenticatorAttachment || undefined,
            clientExtensionResults: {},
            response: { clientDataJSON: toText(response.clientDataJSON) },
        };
        if (response.attestationObject) {
            out.response.attestationObject = toText(response.attestationObject);
            out.response.transports = response.getTransports ? response.getTransports() : [];
        } else {
            out.response.authenticatorData = toText(response.authenticatorData);
            out.response.signature = toText(response.signature);
            if (response.userHandle) out.response.userHandle = toText(response.userHandle);
        }
        return JSON.stringify(out);
    }

    function explain(err) {
        if (err.fromServer) return err.message;
        switch (err.name) {
            case 'NotAllowedError':
            case 'AbortError':
                return 'That was cancelled or took too long. Try again.';
            case 'InvalidStateError':
                return 'That device already has a passkey for this account.';
            default:
                return 'Your browser couldn’t use a passkey here. Try again, or try another browser.';
        }
    }

    document.querySelectorAll('form[data-passkey]').forEach((form) => {
        const button = form.querySelector('button[type="submit"]');
        const label = button.querySelector('.label');
        const error = form.querySelector('.form-error');
        const idle = label.textContent;

        function reset() {
            button.disabled = false;
            label.textContent = idle;
            form.elements.credential.value = '';
        }

        form.addEventListener('submit', async (e) => {
            e.preventDefault();
            error.hidden = true;
            button.disabled = true;
            label.textContent = form.dataset.busy;
            try {
                const res = await fetch(form.dataset.options, { method: 'POST' });
                const body = await res.json();
                if (!res.ok) throw Object.assign(new Error(body.error), { fromServer: true });

                const publicKey = decodeOptions(body.options);
                const credential = form.dataset.passkey === 'create'
                    ? await navigator.credentials.create({ publicKey })
                    : await navigator.credentials.get({ publicKey });
                form.elements.ceremony.value = body.ceremony;
                form.elements.credential.value = encodeCredential(credential);
                form.submit();
            } catch (err) {
                reset();
                error.textContent = explain(err);
                error.hidden = false;
            }
        });

        // Coming back with the back button brings the page back as it was left.
        window.addEventListener('pageshow', (e) => { if (e.persisted) reset(); });
    });
})();
