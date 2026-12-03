// Starts the UI that the documentation page loaded in the script before
// this one. The page says which UI and where the document is in this
// script's data- attributes, so the page holds no inline script and a
// Content-Security-Policy without 'unsafe-inline' allows it.
(function () {
  var script = document.currentScript
  var url = script.getAttribute('data-document')

  if (script.getAttribute('data-ui') === 'swagger') {
    window.SwaggerUIBundle({
      url: url,
      dom_id: '#swagger-ui',
      deepLinking: true,
      // Swagger UI would otherwise send the document's URL to
      // validator.swagger.io for a badge.
      validatorUrl: null,
    })
    return
  }

  window.Scalar.createApiReference('#app', { url: url })
})()
