<!DOCTYPE html>
<html lang="en">
    <head>
        <meta charset="utf-8">
        <meta name="viewport" content="width=device-width, initial-scale=1">
        <title>Sample app</title>
    </head>
    <body>
        <h1>Hello world sample app</h1>
        <p>Counter : <span id="value">{{ $value }}</span></p>
        <button id="add" type="button">+1</button>

        <script nonce="{{ request()->attributes->get('csp_nonce') }}">
            document.getElementById('add').addEventListener('click', async () => {
                const response = await fetch('/api/counter/add', {
                    method: 'POST',
                    headers: { 'Accept': 'application/json' },
                });
                if (response.ok) {
                    const data = await response.json();
                    document.getElementById('value').textContent = data.value;
                }
            });
        </script>
    </body>
</html>
