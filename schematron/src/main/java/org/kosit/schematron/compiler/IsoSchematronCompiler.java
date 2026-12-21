package org.kosit.schematron.compiler;

import java.io.InputStream;
import java.net.URI;
import java.util.List;
import java.util.Objects;
import java.util.function.Function;

import javax.xml.transform.Source;
import javax.xml.transform.stream.StreamSource;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.schematron.resolve.HardeningResourceResolver;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.s9api.Processor;
import net.sf.saxon.s9api.SaxonApiException;
import net.sf.saxon.s9api.XdmDestination;
import net.sf.saxon.s9api.XdmNode;
import net.sf.saxon.s9api.XsltCompiler;
import net.sf.saxon.s9api.XsltExecutable;
import net.sf.saxon.s9api.XsltTransformer;

public final class IsoSchematronCompiler implements SchematronCompiler {

    public static final String COMPILER_ID = "iso-schematron";

    private static final Logger LOGGER = LoggerFactory.getLogger(IsoSchematronCompiler.class);

    private static final String CP_BASE = "/schematron/iso-schematron-xslt2/";

    /** The location of the skeleton stylesheets, as their system ids give it. */
    private static final URI TRANSPILER_LOCATION = URI.create("classpath:" + CP_BASE);

    private final Processor processor;

    private final XsltExecutable dsdlInclude;

    private final XsltExecutable abstractExpand;

    private final XsltExecutable svrlForXslt2;

    private static @NonNull StreamSource classpathXsl(final String classpathLocation) {
        final InputStream in = IsoSchematronCompiler.class.getResourceAsStream(classpathLocation);
        if (in == null) {
            throw new IllegalStateException("Missing classpath resource: " + classpathLocation);
        }
        final StreamSource s = new StreamSource(in);
        s.setSystemId("classpath:" + classpathLocation);
        return s;
    }

    public IsoSchematronCompiler(final Processor processor) {
        this.processor = Objects.requireNonNull(processor, "processor");
        try {
            final XsltCompiler compiler = this.processor.newXsltCompiler();
            this.dsdlInclude = compiler.compile(classpathXsl(CP_BASE + "iso_dsdl_include.xsl"));
            this.abstractExpand = compiler.compile(classpathXsl(CP_BASE + "iso_abstract_expand.xsl"));
            this.svrlForXslt2 = compiler.compile(classpathXsl(CP_BASE + "iso_svrl_for_xslt2.xsl"));
        } catch (final SaxonApiException e) {
            throw new IllegalStateException("Failed to compile ISO Schematron skeleton meta-stylesheets from classpath", e);
        }
    }

    @Override
    public String getId() {
        return COMPILER_ID;
    }

    @Override
    public Source compileToXslt(final URI schematronUri, final Function<URI, Source> rawResolver) {
        return compileToXslt(schematronUri, rawResolver, null);
    }

    @Override
    public Source compileToXslt(final URI schematronUri, final Function<URI, Source> rawResolver,
            final @Nullable ResourceResolver repositoryResolver) {
        Objects.requireNonNull(schematronUri, "schematronUri");
        Objects.requireNonNull(rawResolver, "rawResolver");

        LOGGER.info("Trying to compile Schematron file {} using ISO Schematron skeleton (classpath-only)", schematronUri);
        try {
            final Source schSource = rawResolver.apply(schematronUri);
            if (schSource == null) {
                throw new IllegalStateException("No Schematron found for " + schematronUri);
            }
            if (schSource.getSystemId() == null) {
                schSource.setSystemId(schematronUri.toString());
            }
            // the includes are loaded by iso_dsdl_include.xsl while it runs, so the resolver goes on the transformers;
            // anything the skeleton itself requests is handed back to the standard resolution
            final ResourceResolver transpilationResolver = HardeningResourceResolver.of(
                    repositoryResolver == null ? null : new TranspilationResolver(repositoryResolver, null, List.of(TRANSPILER_LOCATION)),
                    this.processor);
            // the generated XSLT keeps the xsl:include of the Schematron, which is relative to it
            final URI systemId = URI.create(schSource.getSystemId());
            final XdmNode schDoc = processor.newDocumentBuilder().build(schSource);
            final XdmNode stage1 = transformToNode(dsdlInclude, schDoc, transpilationResolver, systemId);
            final XdmNode stage2 = transformToNode(abstractExpand, stage1, transpilationResolver, systemId);
            final XdmNode xsltStylesheet = transformToNode(svrlForXslt2, stage2, transpilationResolver, systemId);
            return xsltStylesheet.asSource();
        } catch (final SaxonApiException e) {
            throw new IllegalStateException("Error compiling ISO Schematron " + schematronUri + ": " + reasonOf(e), e);
        }
    }

    private static XdmNode transformToNode(final XsltExecutable exec, final XdmNode input, final @NonNull ResourceResolver resolver,
            final URI systemId) throws SaxonApiException {
        final XsltTransformer t = exec.load();
        t.setResourceResolver(resolver);
        t.setInitialContextNode(input);
        final XdmDestination dest = new XdmDestination();
        if (systemId.isAbsolute()) {
            dest.setBaseURI(systemId);
        }
        t.setDestination(dest);
        t.transform();
        return dest.getXdmNode();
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
