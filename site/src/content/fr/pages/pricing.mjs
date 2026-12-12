export default function pricing() {
  const body = `
<header class="page-head">
  <div class="wrap">
    <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › Tarifs</nav>
    <h1>Tarifs</h1>
    <p class="lead">L’application est gratuite, utilisée dans le cadre du <a href="/conditions/#licence">contrat de licence</a> de Radex. Les services d’accompagnement et la synchronisation hébergée sont proposés sur devis.</p>
  </div>
</header>
<section class="section" aria-label="Offres">
  <div class="wrap">
    <div class="note" role="note"><strong>Grille provisoire.</strong> Les offres ci-dessous sont indicatives et les prix ne sont pas encore publiés : <span class="placeholder">[À COMPLÉTER : grille tarifaire]</span>. Contactez-nous pour un devis.</div>
    <div class="plans">
      <article class="card plan">
        <h2 class="feature-title">Logiciel</h2>
        <p class="plan__price">Gratuit</p>
        <p class="muted">Licence d’utilisation gratuite, sans limite de salariés ni de postes.</p>
        <ul class="checks">
          <li>Paie, bulletins, livre de paie</li>
          <li>e-BDS CNSS, virements SIMT 500 / ISO 20022</li>
          <li>Export Sage 100 i7, documents RH</li>
          <li>Pointeuses ZKTeco, navette, congés</li>
          <li>Mises à jour signées</li>
          <li>Synchronisation via votre propre relais (auto-hébergé)</li>
        </ul>
        <a class="btn btn--ghost" href="/telecharger/">Télécharger</a>
      </article>
      <article class="card plan plan--featured">
        <h2 class="feature-title">Multi-sites hébergé</h2>
        <p class="plan__price">Sur devis</p>
        <p class="muted">Relais de synchronisation exploité par Radex.</p>
        <ul class="checks">
          <li>Groupe d’instances siège + établissements</li>
          <li>Chiffrement de bout en bout, relais sans accès aux données</li>
          <li>Option : sauvegardes chiffrées quotidiennes (premium)</li>
          <li>Restauration assistée</li>
        </ul>
        <p class="small muted">Prix : <span class="placeholder">[À COMPLÉTER]</span></p>
        <a class="btn btn--primary" href="/contact/">Demander un devis</a>
      </article>
      <article class="card plan">
        <h2 class="feature-title">Accompagnement</h2>
        <p class="plan__price">Sur devis</p>
        <p class="muted">Pour démarrer vite et sereinement.</p>
        <ul class="checks">
          <li>Reprise des données (Excel, Sage, autre logiciel)</li>
          <li>Paramétrage société, rubriques et modèles</li>
          <li>Recette du premier fichier banque et de la première e-BDS</li>
          <li>Formation des utilisateurs</li>
          <li>Support prioritaire</li>
        </ul>
        <p class="small muted">Prix : <span class="placeholder">[À COMPLÉTER]</span></p>
        <a class="btn btn--ghost" href="/contact/">Nous contacter</a>
      </article>
    </div>
    <p class="small muted mt-2">Les prix seront indiqués hors taxes, en dirhams marocains. La gratuité du logiciel ne comprend ni garantie ni support : voir les <a href="/conditions/">conditions d’utilisation</a>.</p>
  </div>
</section>`;
  return {
    path: "/tarifs/",
    title: "Tarifs",
    description: "Radex Paie & RH est gratuit. Synchronisation multi-sites hébergée, sauvegardes chiffrées et accompagnement sur devis.",
    body,
    priority: "0.7",
  };
}
