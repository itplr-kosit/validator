package org.kosit.schematron;

import java.net.URI;
import java.util.Collection;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.concurrent.ConcurrentHashMap;

import javax.xml.transform.Source;
import javax.xml.transform.TransformerException;
import javax.xml.transform.URIResolver;
import javax.xml.transform.stream.StreamSource;
import javax.xml.validation.Schema;
import javax.xml.validation.SchemaFactory;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.base.string.StringHelper;
import org.kosit.base.xml.HardenedXmlReader;
import org.kosit.schematron.compiler.SchematronCompiler;
import org.kosit.schematron.resolve.HardeningResourceResolver;
import org.kosit.schematron.resolve.LocalResourceResolver;
import org.kosit.schematron.resolve.RelativeUriResolver;
import org.kosit.schematron.resolve.RemoteResolvingStrategy;
import org.kosit.schematron.resolve.ResolvingConfigurationStrategy;
import org.kosit.schematron.resolve.StrictLocalResolvingStrategy;
import org.kosit.schematron.resolve.StrictRelativeResolvingStrategy;
import org.kost.validator.api.xml.CollectingErrorEventHandler;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.xml.sax.SAXException;

import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.lib.UnparsedTextURIResolver;
import net.sf.saxon.s9api.Processor;
import net.sf.saxon.s9api.SaxonApiException;
import net.sf.saxon.s9api.XPathCompiler;
import net.sf.saxon.s9api.XPathExecutable;
import net.sf.saxon.s9api.XsltCompiler;
import net.sf.saxon.s9api.XsltExecutable;

/**
 * Repository for various XML artifacts used to process the validation scenarios.
 *
 * @author Andreas Penski
 */
public class ContentRepository {

    private static final record CacheKey(String compilerId, URI uri) {
    }

    private static final Logger LOGGER = LoggerFactory.getLogger(ContentRepository.class);

    private final Processor processor;

    private final URI repository;

    private final ResourceResolver resolver;

    private final UnparsedTextURIResolver unparsedTextURIResolver;

    private final ResolvingConfigurationStrategy resolvingConfigurationStrategy;

    /**
     * The resolver that confines every access of the rule sets of this repository to the repository - their includes
     * and imports, <code>sch:include</code>, <code>document()</code> - or <code>null</code> when they are not confined.
     */
    private final @Nullable RelativeUriResolver confiningResolver;

    /**
     * The resolver a rule set of this repository runs with: the one of {@link #runtimeResolverOf}, which decides what
     * it may read, wrapped so that what it reads is parsed with the hardened reader.
     */
    private final ResourceResolver runtimeResolver;

    private final Map<CacheKey, Source> schematronXsltCache = new ConcurrentHashMap<>();

    /**
     * Compiled XML Schemas of this repository, by the artifact URIs they were built from.
     * <p>
     * A {@link Schema} is immutable and thread-safe by the JAXP contract, so one compilation per URI set serves every
     * document and every thread. Without it each run recompiled the schema from disk, which for a set like UBL or CII
     * is the most expensive thing the pipeline does.
     * </p>
     */
    private final Map<List<String>, Schema> schemaCache = new ConcurrentHashMap<>();

    private final SchematronCompilerRegistry compilerRegistry;

    /**
     * Creates a new {@link ContentRepository} based on configured security and resolving strategy and the specified
     * repository location.
     *
     * @param processor Saxon processor to use
     * @param strategy the security and resolving strategy
     * @param repository the repository.
     */
    public ContentRepository(final Processor processor, final ResolvingConfigurationStrategy strategy, final URI repository) {
        this(processor, repository, strategy.createResourceResolver(repository), strategy.createUnparsedTextURIResolver(repository),
                strategy, SchematronCompilerRegistry.defaultSchematronCompilerRegistry(processor));
    }

    protected ContentRepository(final Processor processor, final URI repository, final ResourceResolver resolver,
            final UnparsedTextURIResolver unparsedTextURIResolver, final ResolvingConfigurationStrategy resolvingConfigurationStrategy,
            final SchematronCompilerRegistry compilerRegistry) {
        this.processor = processor;
        this.repository = repository;
        this.resolver = resolver;
        this.unparsedTextURIResolver = unparsedTextURIResolver;
        this.resolvingConfigurationStrategy = resolvingConfigurationStrategy;
        this.compilerRegistry = compilerRegistry;
        this.confiningResolver = confiningResolverOf(resolvingConfigurationStrategy, resolver);
        // also without a confining resolver, as with ALLOW_REMOTE, what a rule set reads is parsed with the hardened
        // reader
        this.runtimeResolver = HardeningResourceResolver.of(runtimeResolverOf(resolvingConfigurationStrategy, this.confiningResolver),
                processor);
    }

    /**
     * Only {@link org.kosit.schematron.resolve.ResolvingMode#STRICT_RELATIVE} confines the artifacts to the repository:
     * its strategy and a custom strategy derived from it. {@link StrictLocalResolvingStrategy} and
     * {@link RemoteResolvingStrategy} derive from it as well, but loosen it on purpose. A strategy whose resolver is not
     * a {@link RelativeUriResolver} decides on its own.
     */
    private static @Nullable RelativeUriResolver confiningResolverOf(final @NonNull ResolvingConfigurationStrategy strategy,
            final @Nullable ResourceResolver resolver) {
        if (strategy instanceof StrictRelativeResolvingStrategy && !(strategy instanceof StrictLocalResolvingStrategy)
                && !(strategy instanceof RemoteResolvingStrategy) && resolver instanceof final RelativeUriResolver relativeUriResolver) {
            return relativeUriResolver;
        }
        return null;
    }

    /**
     * The resolver a rule set runs with: the confining one for
     * {@link org.kosit.schematron.resolve.ResolvingMode#STRICT_RELATIVE}, one for local files only for
     * {@link org.kosit.schematron.resolve.ResolvingMode#STRICT_LOCAL} - {@link RemoteResolvingStrategy} derives from
     * its strategy, but keeps the resolution of Saxon.
     */
    private static @Nullable ResourceResolver runtimeResolverOf(final @NonNull ResolvingConfigurationStrategy strategy,
            final @Nullable RelativeUriResolver confiningResolver) {
        if (confiningResolver != null) {
            return confiningResolver;
        }
        if (strategy instanceof StrictLocalResolvingStrategy && !(strategy instanceof RemoteResolvingStrategy)) {
            return new LocalResourceResolver();
        }
        return null;
    }

    public final Processor getProcessor() {
        return this.processor;
    }

    /**
     * @return the base URI this repository resolves artifacts against. Never {@code null}.
     */
    public final URI getRepository() {
        return this.repository;
    }

    /**
     * Returns the {@link URIResolver} to use for resolving xml artifacts.
     *
     * @return the resolver
     */
    public final ResourceResolver getResolver() {
        return this.resolver;
    }

    public final UnparsedTextURIResolver getUnparsedTextURIResolver() {
        return this.unparsedTextURIResolver;
    }

    public final ResolvingConfigurationStrategy getResolvingConfigurationStrategy() {
        return this.resolvingConfigurationStrategy;
    }

    /**
     * Loads an XSLT rule set of this repository - one transpiled ahead of time - for a run: with the resolver that
     * confines what it reads while it runs, see {@link XsltRuleSet}.
     *
     * @param uri the location of the XSLT, relative to this repository
     * @return the rule set. Never {@code null}.
     */
    public @NonNull XsltRuleSet loadXsltRuleSet(final @NonNull URI uri) {
        return new XsltRuleSet(loadXsltScript(uri), this.runtimeResolver);
    }

    /**
     * Loads a Schematron of this repository for a run, transpiled with the given compiler and with the resolver that
     * confines what it reads while it runs, see {@link XsltRuleSet}.
     *
     * @param compilerId the id of the Schematron compiler
     * @param schUri the location of the Schematron, relative to this repository
     * @return the rule set. Never {@code null}.
     */
    public @NonNull XsltRuleSet loadSchematronRuleSet(final @NonNull String compilerId, final @NonNull URI schUri) {
        return new XsltRuleSet(loadSchematronXslt(compilerId, schUri), this.runtimeResolver);
    }

    /**
     * Compiles the given sources into a schema. Not cached - the sources may be streams, which only read once.
     *
     * @param schemaSources the schema documents
     * @return the compiled schema
     */
    public Schema createSchema(final @NonNull Source @NonNull [] schemaSources) {
        Objects.requireNonNull(schemaSources);

        // a SchemaFactory is not thread-safe by its own contract, and one repository serves every request thread of a
        // server, so each compilation gets its own. The strategy hands out a fresh, hardened factory per call
        final SchemaFactory factory = this.resolvingConfigurationStrategy.createSchemaFactory();
        if (this.confiningResolver != null) {
            // xs:include, xs:import and xs:redefine stay within the repository; the factory alone allows any file
            factory.setResourceResolver(this.confiningResolver);
        }
        try {
            return factory.newSchema(schemaSources);
        } catch (final SAXException | IllegalStateException e) {
            throw new IllegalArgumentException("Can not load schema from sources " + schemaSources[0].getSystemId() + ": " + e.getMessage(),
                    e);
        }
    }

    /**
     * Loads an XSL from the given URI.
     *
     * @param uri the URI of the XSL definition
     * @return an XSLT executable
     */
    public XsltExecutable loadXsltScript(final URI uri) {
        LOGGER.info("  Loading XSLT script from  {}", uri);
        final XsltCompiler xsltCompiler = processor.newXsltCompiler();
        final CollectingErrorEventHandler listener = new CollectingErrorEventHandler();
        try {
            xsltCompiler.setErrorListener(listener);
            // the resolver of the strategy decides what an xsl:include or xsl:import may load, or the default
            // resolution if there is none; either way the module is parsed with the hardened reader
            xsltCompiler.setResourceResolver(HardeningResourceResolver.of(resolver, processor));
            return xsltCompiler.compile(resolveRuleFile(uri));
        } catch (final SaxonApiException e) {
            listener.getErrors().forEach(event -> event.log(LOGGER));
            throw new IllegalStateException("Can not compile xslt executable for uri " + uri, e);
        } finally {
            if (!listener.hasErrors() && listener.hasEvents()) {
                LOGGER.warn("Received warnings or errors while loading a xslt script " + uri);
                listener.getErrors().forEach(e -> e.log(LOGGER));
            }
        }
    }

    public XsltExecutable loadSchematronXslt(final String compilerId, final URI schUri) {
        LOGGER.info("Loading or compiling Schematron " + schUri + " using compiler " + compilerId);

        final SchematronCompiler compiler = compilerRegistry.get(compilerId);
        if (compiler == null)
            throw new IllegalStateException("Failed to resolve Schematron compiler with ID '" + compilerId + "'");

        final CacheKey key = new CacheKey(compilerId, schUri);
        final Source xsltSource = schematronXsltCache.computeIfAbsent(key,
                _ -> compiler.compileToXslt(schUri, this::resolveRuleFile, this.confiningResolver));
        final XsltCompiler xsltCompiler = processor.newXsltCompiler();
        // the generated XSLT carries the URI of the Schematron, so its xsl:include and xsl:import are resolved against
        // the Schematron, checked like those of any other XSLT of the repository and parsed with the hardened reader
        xsltCompiler.setResourceResolver(HardeningResourceResolver.of(this.confiningResolver, processor));
        try {
            return xsltCompiler.compile(xsltSource);
        } catch (final SaxonApiException e) {
            throw new IllegalStateException("Can not compile xslt executable for uri " + schUri, e);
        }
    }

    /**
     * Creates the schema of the given artifact, resolved in this repository. Compiled once and then served from the
     * cache.
     *
     * @param uri the URI of the schema artifact
     * @return the compiled schema
     */
    public Schema createSchema(final @NonNull URI uri) {
        return cachedSchema(List.of(uri.toString()));
    }

    /**
     * Creates a schema based on the given URIs. Compiled once per URI set and then served from the cache.
     *
     * @param uris the uris in string representation
     * @return the schema
     */
    public Schema createSchema(final Collection<String> uris) {
        return cachedSchema(List.copyOf(uris));
    }

    private Schema cachedSchema(final List<String> uris) {
        // a failed compilation throws out of the mapping function and is not remembered, so a repaired artifact is
        // picked up on the next run
        return this.schemaCache.computeIfAbsent(uris, key -> createSchema(key.stream().map(this::resolveRequired).toArray(Source[]::new)));
    }

    private Source resolveRequired(final String uri) {
        final Source resolved = resolveInRepository(URI.create(uri));
        if (resolved == null) {
            throw new IllegalStateException("Failed to resolve URI " + uri);
        }
        return resolved;
    }

    /**
     * Resolves a rule file - a Schematron or an XSLT - for the hardened reader, see {@link HardenedXmlReader#harden}.
     */
    private Source resolveRuleFile(final URI source) {
        final Source resolved = resolveInRepository(source);
        return resolved != null ? HardenedXmlReader.harden(resolved) : null;
    }

    private Source resolveInRepository(final URI source) {
        try {
            if (this.resolver == null) {
                // TODO how is the correct artifact found without a resolver?
                // assume local
                final URI resolved = RelativeUriResolver.resolve(source, this.repository);
                return new StreamSource(resolved.toASCIIString());
            }

            final ResourceRequest r = new ResourceRequest();
            r.baseUri = this.repository.toString();
            r.relativeUri = source.toString();
            return this.resolver.resolve(r);
        } catch (final TransformerException e) {
            LOGGER.error("Error resolving source " + source, e);
            throw new IllegalStateException("Can not resolve " + source + " in repository " + this.repository, e);
        }
    }

    /**
     * Creates an {@link XPathExecutable} based on the given information.
     *
     * @param expression the XPATH expression
     * @param namespaces optional namespace mappings
     * @return a compiled executable
     */
    public XPathExecutable createXPath(final String expression, @Nullable final Map<String, String> namespaces) {
        try {
            final XPathCompiler compiler = processor.newXPathCompiler();
            if (namespaces != null)
                for (final var e : namespaces.entrySet())
                    compiler.declareNamespace(e.getKey(), e.getValue());

            return compiler.compile(expression);
        } catch (final SaxonApiException e) {
            throw new IllegalStateException("Can not compile xpath match expression '"
                    + (StringHelper.isNotBlank(expression) ? expression : "EMPTY EXPRESSION") + "'", e);
        }
    }
}
