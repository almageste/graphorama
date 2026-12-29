// Texts of the home page. fr.mjs has the same shape: the build fails if a key is missing.
export default {
  title: 'Graphorama, the photo gallery you host yourself',
  description: 'Free software to put your photos online on your own site, choose its look, and sell prints and photo books if you want to.',
  heading: 'Your photos, on your own site.',
  intro: 'Graphorama is a free photo gallery that runs on your own server. Publish from your browser, choose how it looks, and sell prints and photo books if you want to.',
  start: 'Get started',
  watch: 'Watch the video tour',
  code: 'See the code',
  shots: {
    home: 'Home page of a sample gallery: a large photo of ridges at sunrise, under the name of the photographer',
    phone: 'Page of a photo on a phone: a lighthouse at dusk',
    upload: 'Upload page of the administration: three photos ready to publish, with their titles, series, tags and print sizes',
    sale: 'Page of a photo with its technical details and four print sizes for sale, one of them in a limited edition of 30, with 26 left',
  },
  doors: {
    label: 'Documentation',
    items: [
      { title: 'Quick start', text: 'Try Graphorama on your computer, or put your gallery online with one command.', links: [['Choose your way', 'quickstart/'], ['Install on a server, step by step', 'install/']] },
      { title: 'Guides', text: 'Publish, change the look, sell prints and books, update and back up: one page for each job.', links: [['All the guides', 'guides/'], ['Publish and organize photos', 'admin/']] },
      { title: 'Contribute', text: 'How the code is organized, the HTTP API, and how to propose a change.', links: [['Architecture', 'architecture/'], ['API reference', 'api/'], ['Work on the code', 'contributing/']] },
    ],
  },
  tour: {
    title: 'See it at work',
    text: 'Publish, choose a look, sell a numbered print or a photo book: the whole tour in a little over two minutes, without sound.',
    label: 'Video tour of Graphorama, without sound',
    link: ['What the video shows, step by step', 'tour/'],
  },
  looks: {
    title: 'A look you choose',
    text: 'Start from one of six styles, then change the colors, the logo, the texts and the fonts (19 to choose from) with a live preview. Visitors see nothing until you publish.',
    legend: 'Style of the sample gallery',
    names: { light: 'Light gallery', darkroom: 'Darkroom', 'old-paper': 'Old paper', workshop: 'Workshop', mist: 'Mist', notebook: 'Notebook' },
    alt: 'The same series page in the style',
    link: ['About themes and appearance', 'themes/'],
  },
  publish: {
    title: 'Drop your photos, press Publish',
    text: 'Your browser makes the web sizes, adds the watermark and removes the metadata, GPS position included. The originals stay on your computer.',
    points: ['Series and tags, in the order you choose', 'Tags suggested by AI if you turn it on, never published before you approve them', 'A command line for those who export in batches'],
    link: ['Publish and organize photos', 'admin/'],
  },
  sell: {
    title: 'Sell prints and books, if you want to',
    text: 'Choose the sizes and the prices. Your visitors pay by card through your own Stripe account, without creating an account on your site.',
    points: ['Numbered prints in limited editions, with a register and a certificate to sign', 'Your photo books, with a few pages to look through, on the page of their series', 'Shipping costs by group of products, shown before payment', 'You check each order before it goes to the lab, or let Gelato print and ship it', 'The buyer follows the order on a private page', 'Print files stay private: nobody downloads them from the site'],
    link: ['How selling works', 'sales/'],
  },
  own: {
    title: 'It stays yours',
    items: [
      ['On your server', 'At your address, with automatic HTTPS and a copy of the database every night.'],
      ['No tracker', 'No advertising, no visitor statistics, and no cookie banner to click.'],
      ['Several sites', 'Each with its own domain, look and accounts, on the same installation.'],
      ['Two languages', 'The gallery and its administration in English or in French.'],
    ],
  },
  build: {
    title: 'Built to be read and changed',
    text: 'One Go binary, one PostgreSQL database. The business rules sit in the middle and know nothing of the services around them: each one is an adapter you can replace, or leave out.',
    inbound: ['Entry points', ['Public pages', 'Administration', 'HTTP API and command line', 'Webhooks']],
    core: ['Core', ['Use cases', 'Business rules']],
    outbound: ['Adapters', ['PostgreSQL', 'Disk or S3 storage', 'Stripe, Gelato', 'SMTP, AI for tags']],
    links: [['Architecture', 'architecture/'], ['API reference', 'api/'], ['Work on the code', 'contributing/']],
  },
  end: {
    title: 'Put yours online',
    text: 'On a Debian or Ubuntu server whose domain name already points to it:',
    copy: 'Copy',
    copied: 'Copied',
    link: ['The installation guide', 'install/'],
  },
  // Replace these texts before version 1.0 (src/soon.mjs).
  soon: { title: 'Soon on your server', text: 'With version 1.0, a single command will install your gallery on a Debian or Ubuntu server. The guide already shows each step.' },
  footer: { license: 'Free software, AGPL-3.0 license', sample: 'The gallery shown is an example. Its landscapes are drawn by a program.', other: ['Français', '/fr/', 'fr'] },
};
