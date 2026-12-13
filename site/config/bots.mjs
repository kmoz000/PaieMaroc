// Crawler policy — single source for /robots.txt and /bots.txt.
// `access`: "allow" (public pages; never /api/ or private paths) or "deny".

export const PRIVATE_PATHS = ["/api/", "/contact/merci/", "/contact/erreur/"];

export const BOTS = [
  // Search engines
  { ua: "Googlebot", operator: "Google", kind: "Moteur de recherche", purpose: "Indexation pour Google Search", access: "allow" },
  { ua: "Bingbot", operator: "Microsoft", kind: "Moteur de recherche", purpose: "Indexation pour Bing (et les services qui s’appuient sur Bing)", access: "allow" },
  { ua: "Applebot", operator: "Apple", kind: "Moteur de recherche", purpose: "Indexation pour Spotlight, Siri et Safari", access: "allow" },
  { ua: "DuckDuckBot", operator: "DuckDuckGo", kind: "Moteur de recherche", purpose: "Indexation pour DuckDuckGo", access: "allow" },
  { ua: "YandexBot", operator: "Yandex", kind: "Moteur de recherche", purpose: "Indexation pour Yandex", access: "allow" },
  // AI assistants and AI search
  { ua: "GPTBot", operator: "OpenAI", kind: "IA — entraînement", purpose: "Collecte de pages publiques pour les modèles d’OpenAI", access: "allow" },
  { ua: "OAI-SearchBot", operator: "OpenAI", kind: "IA — recherche", purpose: "Résultats de recherche de ChatGPT", access: "allow" },
  { ua: "ChatGPT-User", operator: "OpenAI", kind: "IA — à la demande", purpose: "Pages consultées à la demande d’un utilisateur de ChatGPT", access: "allow" },
  { ua: "ClaudeBot", operator: "Anthropic", kind: "IA — entraînement", purpose: "Collecte de pages publiques pour les modèles Claude", access: "allow" },
  { ua: "Claude-User", operator: "Anthropic", kind: "IA — à la demande", purpose: "Pages consultées à la demande d’un utilisateur de Claude", access: "allow" },
  { ua: "Claude-SearchBot", operator: "Anthropic", kind: "IA — recherche", purpose: "Recherche web pour Claude", access: "allow" },
  { ua: "PerplexityBot", operator: "Perplexity", kind: "IA — recherche", purpose: "Index de Perplexity", access: "allow" },
  { ua: "Perplexity-User", operator: "Perplexity", kind: "IA — à la demande", purpose: "Pages consultées à la demande d’un utilisateur de Perplexity", access: "allow" },
  { ua: "Google-Extended", operator: "Google", kind: "IA — entraînement", purpose: "Contrôle l’usage des pages pour Gemini et Vertex AI (pas l’indexation Google Search)", access: "allow" },
  { ua: "Applebot-Extended", operator: "Apple", kind: "IA — entraînement", purpose: "Contrôle l’usage des pages pour les modèles d’Apple", access: "allow" },
  { ua: "CCBot", operator: "Common Crawl", kind: "Archive ouverte", purpose: "Corpus public Common Crawl (utilisé par de nombreux modèles)", access: "allow" },
  { ua: "Amazonbot", operator: "Amazon", kind: "IA / recherche", purpose: "Alexa et services d’Amazon", access: "allow" },
  { ua: "Meta-ExternalAgent", operator: "Meta", kind: "IA — entraînement", purpose: "Collecte pour les modèles de Meta", access: "allow" },
  { ua: "Bytespider", operator: "ByteDance", kind: "IA — entraînement", purpose: "Collecte pour les modèles de ByteDance", access: "allow" },
];
