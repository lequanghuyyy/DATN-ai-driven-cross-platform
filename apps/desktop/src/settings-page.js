const input = document.getElementById('origin');
const error = document.getElementById('error');
window.server.get().then(origin => { input.value = origin; input.select(); });
document.getElementById('form').addEventListener('submit', async event => {
  event.preventDefault();
  error.textContent = '';
  const result = await window.server.set(input.value);
  if (result.error) error.textContent = result.error;
});
