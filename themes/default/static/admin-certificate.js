// Certificate of authenticity (F-75): button that opens the print window. Without this script, the
// button stays hidden and the page prints from the menu of the browser.
(() => {
  const button = document.getElementById('certificate-print');
  button.addEventListener('click', () => window.print());
  button.hidden = false;
})();
