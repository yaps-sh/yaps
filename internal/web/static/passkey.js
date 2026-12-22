// Runs the browser's passkey prompt for forms marked with data-passkey, then
// submits them with the answer.
(function () {
    const { startRegistration, startAuthentication } = SimpleWebAuthnBrowser;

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

                const prompt = form.dataset.passkey === 'create' ? startRegistration : startAuthentication;
                const credential = await prompt({ optionsJSON: body.options });
                form.elements.ceremony.value = body.ceremony;
                form.elements.credential.value = JSON.stringify(credential);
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
