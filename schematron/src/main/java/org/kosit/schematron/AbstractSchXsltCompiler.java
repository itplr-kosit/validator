package org.kosit.schematron;

import java.net.URI;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.function.Function;

import javax.xml.transform.Source;
import javax.xml.transform.TransformerFactory;
import javax.xml.transform.URIResolver;
import javax.xml.transform.dom.DOMSource;
import javax.xml.transform.stream.StreamSource;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.schematron.compiler.SchematronCompiler;
import org.kosit.schematron.compiler.TranspilationResolver;
import org.kost.validator.api.saxon.ProcessorProvider;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.w3c.dom.Document;
import org.xmlresolver.XMLResolver;

import name.dmaus.schxslt.Compiler;
import name.dmaus.schxslt.SchematronException;
import name.dmaus.schxslt.adapter.Adapter;
import net.sf.saxon.TransformerFactoryImpl;
import net.sf.saxon.lib.ResourceResolver;

/**
 * Base of the {@link SchematronCompiler}s that transpile with a SchXslt {@link Adapter}.
 * <p>
 * The class is effectively thread-safe: without a repository resolver it uses a single, immutable {@link Compiler}
 * instance, which in turn is designed to be used safely from multiple threads; with one it builds a {@link Compiler}
 * per call.
 * </p>
 */
public abstract class AbstractSchXsltCompiler implements SchematronCompiler {

    private static final Logger LOGGER = LoggerFactory.getLogger(AbstractSchXsltCompiler.class);

    /** The query bindings SchXslt knows, to find the transpiler stylesheets of an adapter. */
    private static final List<String> QUERY_BINDINGS = List.of("xslt", "xslt2", "xslt3");

    private final Adapter adapter;

    /** The compiler for a transpilation without repository resolver, which resolves everything as SchXslt does. */
    private final Compiler compiler;

    /** The classpath folders of the transpiler stylesheets of the adapter. */
    private final List<URI> transpilerLocations;

    private final String compilerName;

    protected AbstractSchXsltCompiler(@NonNull final Adapter adapter, @NonNull final String compilerName) {
        this.adapter = adapter;
        // as SchXslt does by default, but with a hardened factory
        this.compiler = new Compiler(adapter, hardenedTransformerFactory(new XMLResolver().getURIResolver()));
        this.transpilerLocations = transpilerLocations(adapter);
        this.compilerName = compilerName;
    }

    private static List<URI> transpilerLocations(final Adapter adapter) {
        final List<URI> ret = new ArrayList<>();
        for (final String queryBinding : QUERY_BINDINGS) {
            try {
                adapter.getTranspilerStylesheets(queryBinding).forEach(s -> ret.add(TranspilationResolver.locationOf(s)));
            } catch (final SchematronException e) {
                // the adapter does not support this query binding
            }
        }
        return ret;
    }

    /**
     * A {@link Compiler} holds a {@link TransformerFactory}, whose resolver also serves the transformers it creates, so
     * a repository resolver needs a compiler and a factory of its own.
     */
    private Compiler compilerFor(final @Nullable ResourceResolver repositoryResolver) {
        if (repositoryResolver == null) {
            return this.compiler;
        }
        return new Compiler(this.adapter, hardenedTransformerFactory(
                new TranspilationResolver(repositoryResolver, new XMLResolver().getURIResolver(), this.transpilerLocations)));
    }

    /**
     * SchXslt parses the Schematron and its includes with the {@link TransformerFactory} it is given, which has a Saxon
     * configuration of its own, so its parser has to be hardened here: a DOCTYPE in a rule file is rejected in every
     * resolving mode.
     */
    private static @NonNull TransformerFactory hardenedTransformerFactory(final @NonNull URIResolver resolver) {
        final TransformerFactoryImpl factory = new TransformerFactoryImpl();
        ProcessorProvider.useHardenedParsers(factory.getConfiguration());
        factory.setURIResolver(resolver);
        return factory;
    }

    @Override
    public DOMSource compileToXslt(final URI schematronUri, final Function<URI, Source> rawResolver) {
        return compileToXslt(schematronUri, rawResolver, null);
    }

    @Override
    public DOMSource compileToXslt(final URI schematronUri, final Function<URI, Source> rawResolver,
            final @Nullable ResourceResolver repositoryResolver) {
        LOGGER.info("Trying to compile Schematron file '" + schematronUri + "' using " + compilerName);
        try {
            final Source schSource = rawResolver.apply(schematronUri);
            if (schSource == null) {
                throw new IllegalStateException("No Schematron found for " + schematronUri);
            }

            if (schSource.getSystemId() == null && schSource instanceof StreamSource) {
                schSource.setSystemId(schematronUri.toString());
            }

            // or null, if you don't need any options
            final Document stylesheetDoc = compilerFor(repositoryResolver).compile(schSource, Map.of());
            // the generated XSLT keeps the xsl:include and xsl:import of the Schematron, which are relative to it
            return new DOMSource(stylesheetDoc, schSource.getSystemId() != null ? schSource.getSystemId() : stylesheetDoc.getDocumentURI());
        } catch (final SchematronException e) {
            throw new IllegalStateException("Error compiling '" + schematronUri + "' unsing " + compilerName + ": " + reasonOf(e), e);
        }
    }

    /**
     * @return the message of the innermost cause, which says why the compilation failed, e.g. that an include is not
     *         within the repository
     */
    private static String reasonOf(final Throwable e) {
        Throwable cause = e;
        while (cause.getCause() != null && cause.getCause() != cause) {
            cause = cause.getCause();
        }
        return cause.getMessage();
    }
}
